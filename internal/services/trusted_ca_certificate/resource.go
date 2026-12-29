// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package trusted_ca_certificate

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

var (
	_ resource.Resource                = (*TrustedCACertificateResource)(nil)
	_ resource.ResourceWithConfigure   = (*TrustedCACertificateResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*TrustedCACertificateResource)(nil)
	_ resource.ResourceWithImportState = (*TrustedCACertificateResource)(nil)
)

// TrustedCACertificateResource manages sreagent_trusted_ca_certificate resources on the SRE Agent data plane.
type TrustedCACertificateResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_trusted_ca_certificate resource.
func NewResource() resource.Resource {
	return &TrustedCACertificateResource{}
}

func (r *TrustedCACertificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_trusted_ca_certificate"
}

func (r *TrustedCACertificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = trustedCACertificateResourceSchema()
}

func (r *TrustedCACertificateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *TrustedCACertificateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Trusted CA certificate entry", "sreagent_trusted_ca_certificate")
}

func (r *TrustedCACertificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan TrustedCACertificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hostPattern := plan.HostPattern.ValueString()
	certificates, diags := plan.validatedCertificates(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent trusted CA certificate entry", map[string]any{"host_pattern": hostPattern})

	created, err := r.client.CreateTrustedCAEntry(ctx, hostPattern, certificates)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("host_pattern"),
				"Trusted CA Certificates Already Exist",
				fmt.Sprintf("Host pattern %q already has trusted CA certificates on this SRE Agent. Import them into Terraform state instead of replacing them (for example: `terraform import sreagent_trusted_ca_certificate.<resource_name> %q`).", hostPattern, hostPattern),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Trusted CA Certificates",
			err.Error(),
		)
		return
	}

	state, diags := fromAPIEntry(ctx, created, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TrustedCACertificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state TrustedCACertificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hostPattern := state.HostPattern.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent trusted CA certificate entry", map[string]any{"host_pattern": hostPattern})

	entry, err := r.client.GetTrustedCAEntry(ctx, hostPattern)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Trusted CA Certificates Not Found",
				fmt.Sprintf("The trusted CA certificates for host pattern %q were deleted outside Terraform and will be removed from state.", hostPattern),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Trusted CA Certificates",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Trusted CA certificate entry", "sreagent_trusted_ca_certificate", hostPattern, entry.Detail()) {
		return
	}

	refreshed, diags := fromAPIEntry(ctx, entry, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *TrustedCACertificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan TrustedCACertificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hostPattern := plan.HostPattern.ValueString()
	certificates, diags := plan.validatedCertificates(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent trusted CA certificate entry", map[string]any{"host_pattern": hostPattern})

	updated, err := r.client.UpdateTrustedCAEntry(ctx, hostPattern, certificates)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Trusted CA Certificates",
			err.Error(),
		)
		return
	}

	newState, diags := fromAPIEntry(ctx, updated, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *TrustedCACertificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state TrustedCACertificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hostPattern := state.HostPattern.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Trusted CA certificate entry", hostPattern) || resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent trusted CA certificate entry", map[string]any{"host_pattern": hostPattern})

	if err := r.client.DeleteTrustedCAEntry(ctx, hostPattern); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Trusted CA Certificates",
			err.Error(),
		)
		return
	}
}

// Values from other resources can still be unknown during plan validation.
func (m TrustedCACertificateModel) validatedCertificates(ctx context.Context) ([]string, diag.Diagnostics) {
	certs, diags := tfconv.StringSetToSorted(ctx, m.Certificates)
	for _, cert := range certs {
		if _, err := certificateThumbprints(cert); err != nil {
			diags.AddAttributeError(path.Root("certificates"), "Invalid CA Certificate", err.Error())
			break
		}
	}
	return certs, diags
}

func (r *TrustedCACertificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validateHostPattern(req.ID); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("host_pattern"), req.ID)...)
}
