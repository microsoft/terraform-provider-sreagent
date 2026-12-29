// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package trusted_ca_certificate

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// TrustedCACertificateModel maps the sreagent_trusted_ca_certificate resource and data source.
type TrustedCACertificateModel struct {
	HostPattern        types.String `tfsdk:"host_pattern"`
	Certificates       types.Set    `tfsdk:"certificates"`
	CertificateDetails types.List   `tfsdk:"certificate_details"`
}

var certificateDetailType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"thumbprint": types.StringType,
	"subject":    types.StringType,
	"not_after":  types.StringType,
}}

func fromAPIEntry(ctx context.Context, entry *client.TrustedCAEntry, prior TrustedCACertificateModel) (TrustedCACertificateModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	pems := make([]string, 0, len(entry.Certificates))
	remote := make([]string, 0, len(entry.Certificates))
	details := make([]attr.Value, 0, len(entry.Certificates))
	for _, cert := range entry.Certificates {
		// The server drops the final newline. Adding it back matches what file() reads from a typical PEM file.
		pems = append(pems, strings.TrimRight(cert.PEM, "\r\n")+"\n")
		remote = append(remote, strings.ToLower(cert.Thumbprint))
		detail, d := types.ObjectValue(certificateDetailType.AttrTypes, map[string]attr.Value{
			"thumbprint": types.StringValue(cert.Thumbprint),
			"subject":    types.StringValue(cert.Subject),
			"not_after":  types.StringValue(cert.NotAfter),
		})
		diags.Append(d...)
		details = append(details, detail)
	}

	state := TrustedCACertificateModel{HostPattern: tfconv.PreserveCaseName(entry.HostPattern, prior.HostPattern)}
	var d diag.Diagnostics
	state.CertificateDetails, d = types.ListValue(certificateDetailType, details)
	diags.Append(d...)

	// The server re-encodes certificates, so compare the certificates themselves and keep the configured text.
	if configured, d := tfconv.StringSetToSorted(ctx, prior.Certificates); !d.HasError() && sameThumbprints(configured, remote) {
		state.Certificates = prior.Certificates
		return state, diags
	}
	slices.Sort(pems)
	state.Certificates, d = types.SetValueFrom(ctx, types.StringType, slices.Compact(pems))
	diags.Append(d...)
	return state, diags
}

func sameThumbprints(configured, remote []string) bool {
	var local []string
	for _, text := range configured {
		thumbprints, err := certificateThumbprints(text)
		if err != nil {
			return false
		}
		local = append(local, thumbprints...)
	}
	slices.Sort(local)
	slices.Sort(remote)
	return slices.Equal(slices.Compact(local), slices.Compact(remote))
}

// Decode one block at a time: pem.Decode otherwise skips malformed blocks and
// arbitrary text before the next valid certificate.
func certificateThumbprints(text string) ([]string, error) {
	const begin = "-----BEGIN CERTIFICATE-----"
	const end = "-----END CERTIFICATE-----"
	invalid := fmt.Errorf("only CERTIFICATE blocks are allowed; read a PEM file with file() and check each certificate")
	var thumbprints []string
	for text = strings.TrimSpace(text); text != ""; text = strings.TrimSpace(text) {
		if strings.HasPrefix(text, "#") {
			_, text, _ = strings.Cut(text, "\n")
			continue
		}
		part, rest, found := strings.Cut(text, end)
		suffix, next, _ := strings.Cut(rest, "\n")
		if !found || !strings.HasPrefix(part, begin) || strings.Count(part, "-----BEGIN") != 1 || strings.TrimSpace(suffix) != "" {
			return nil, invalid
		}
		block, tail := pem.Decode([]byte(part + end))
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(tail) != 0 {
			return nil, invalid
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return nil, invalid
		}
		sum := sha256.Sum256(block.Bytes)
		thumbprints = append(thumbprints, hex.EncodeToString(sum[:]))
		text = next
	}
	if len(thumbprints) == 0 {
		return nil, fmt.Errorf("value must contain at least one PEM block that starts with -----BEGIN CERTIFICATE-----; read a file with file(), not its path")
	}
	return thumbprints, nil
}

var hostLabelPattern = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)

// validateHostPattern accepts only the form that the server stores, so that the value round-trips.
func validateHostPattern(value string) error {
	if value == "*" {
		return nil
	}
	host := strings.TrimPrefix(value, "*.")
	if _, err := netip.ParseAddr(host); err == nil {
		return fmt.Errorf("host pattern %q must be a host name; IP addresses are not supported", value)
	}
	if len(host) > 253 {
		return fmt.Errorf("host pattern %q must not be longer than 253 characters", value)
	}
	for label := range strings.SplitSeq(host, ".") {
		if !hostLabelPattern.MatchString(label) {
			return fmt.Errorf("host pattern %q must be a lowercase host name such as `api.contoso.com`, a leading wildcard such as `*.contoso.com`, or `*`, without a scheme, port, path, or trailing dot", value)
		}
	}
	return nil
}
