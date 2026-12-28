// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package trusted_ca_certificate

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type hostPatternValidator struct{}

func (v hostPatternValidator) Description(_ context.Context) string {
	return "value must be a lowercase host name, a host name with a leading `*.`, or `*`"
}

func (v hostPatternValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v hostPatternValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := validateHostPattern(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Host Pattern", err.Error())
	}
}

type certificateTextValidator struct{}

func (v certificateTextValidator) Description(_ context.Context) string {
	return "value must be PEM text that contains only CERTIFICATE blocks"
}

func (v certificateTextValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v certificateTextValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := certificateThumbprints(req.ConfigValue.ValueString()); err != nil {
		// Report the whole set: a set element path would print the full value, which could hold a private key.
		resp.Diagnostics.AddAttributeError(req.Path.ParentPath(), "Invalid CA Certificate", err.Error())
	}
}

func trustedCACertificateResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Manages the certificate authority (CA) certificates that an Azure SRE Agent trusts when commands in its workspace connect to matching hosts. " +
			"Use it when the agent calls services whose certificates come from a private CA, or when a proxy inspects TLS traffic.",
		Attributes: map[string]rschema.Attribute{
			"host_pattern": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Hosts that the certificates apply to, in lowercase: one host name (`api.contoso.com`), a leading wildcard (`*.contoso.com`), or `*` for every host. IP addresses and ports are not supported. Changing this forces a new resource to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{hostPatternValidator{}},
			},
			"certificates": rschema.SetAttribute{
				ElementType:         types.StringType,
				Required:            true,
				MarkdownDescription: "PEM text of the root or intermediate CA certificates to trust, usually read with `file()`. A value can hold several X.509 certificates. Include only certificate blocks, blank lines, and `#` comments. Never include private keys.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(certificateTextValidator{}),
				},
			},
			"certificate_details": rschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Certificates as the server parsed them.",
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"thumbprint": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "SHA-256 thumbprint in lowercase hexadecimal.",
						},
						"subject": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "Subject distinguished name.",
						},
						"not_after": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "Expiry time in RFC 3339 format.",
						},
					},
				},
			},
		},
	}
}
