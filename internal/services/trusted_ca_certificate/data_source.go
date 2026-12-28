// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package trusted_ca_certificate implements the sreagent_trusted_ca_certificate resource and data source.
package trusted_ca_certificate

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*TrustedCACertificateDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TrustedCACertificateDataSource)(nil)
)

// TrustedCACertificateDataSource reads a single trusted CA certificate entry by host pattern from the SRE Agent data plane.
type TrustedCACertificateDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_trusted_ca_certificate data source.
func NewDataSource() datasource.DataSource {
	return &TrustedCACertificateDataSource{}
}

func (d *TrustedCACertificateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_trusted_ca_certificate"
}

func trustedCACertificateDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"host_pattern": dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Host pattern to look up, exactly as it was created. The data source doesn't match host names against wildcards.",
			Validators:          []validator.String{hostPatternValidator{}},
		},
		"certificates": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "PEM text of the trusted CA certificates, one certificate for each value.",
		},
		"certificate_details": dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Certificates as the server parsed them.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"thumbprint": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "SHA-256 thumbprint in lowercase hexadecimal.",
					},
					"subject": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Subject distinguished name.",
					},
					"not_after": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Expiry time in RFC 3339 format.",
					},
				},
			},
		},
	}
}

func (d *TrustedCACertificateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads the certificate authority (CA) certificates that an Azure SRE Agent trusts for one host pattern.",
		Attributes:          trustedCACertificateDataSourceAttributes(),
	}
}

func (d *TrustedCACertificateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *TrustedCACertificateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data TrustedCACertificateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hostPattern := data.HostPattern.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent trusted CA certificate entry data source", map[string]any{"host_pattern": hostPattern})

	entry, err := d.client.GetTrustedCAEntry(ctx, hostPattern)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Trusted CA Certificates Not Found",
				fmt.Sprintf("No trusted CA certificates for host pattern %q were found on endpoint %q.", hostPattern, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Trusted CA Certificates",
			err.Error(),
		)
		return
	}

	mapped, diags := fromAPIEntry(ctx, entry, TrustedCACertificateModel{})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
