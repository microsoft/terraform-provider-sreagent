// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithConfigure      = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithValidateConfig = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithImportState    = (*PluginMarketplaceResource)(nil)
)

// PluginMarketplaceResource manages sreagent_plugin_marketplace resources on the SRE Agent data plane.
type PluginMarketplaceResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_plugin_marketplace resource.
func NewResource() resource.Resource {
	return &PluginMarketplaceResource{}
}

func (r *PluginMarketplaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_marketplace"
}

func (r *PluginMarketplaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = pluginMarketplaceResourceSchema()
}

func (r *PluginMarketplaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *PluginMarketplaceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Credentials.IsNull() || config.Credentials.IsUnknown() {
		return
	}

	var creds PluginMarketplaceCredentialsModel
	resp.Diagnostics.Append(config.Credentials.As(ctx, &creds, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() || creds.AuthMethod.IsNull() || creds.AuthMethod.IsUnknown() {
		return
	}

	switch creds.AuthMethod.ValueString() {
	case "pat":
		if creds.PatWoVersion.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("credentials").AtName("pat_wo_version"),
				"Missing Required pat_wo_version",
				"Attribute `credentials.pat_wo_version` is required when `credentials.auth_method` is `pat`.",
			)
		}
	case "host-default":
		if !creds.PatWo.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("credentials").AtName("pat_wo"),
				"Invalid Attribute for host-default Credentials",
				"Attribute `credentials.pat_wo` can only be set when `credentials.auth_method` is `pat`.",
			)
		}
		if !creds.PatWoVersion.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("credentials").AtName("pat_wo_version"),
				"Invalid Attribute for host-default Credentials",
				"Attribute `credentials.pat_wo_version` can only be set when `credentials.auth_method` is `pat`.",
			)
		}
	}
}

func (r *PluginMarketplaceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Plugin marketplace", "sreagent_plugin_marketplace")
}

func readConfigPatWo(ctx context.Context, configCreds types.Object) (string, bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	if configCreds.IsNull() || configCreds.IsUnknown() {
		return "", false, diags
	}
	var creds PluginMarketplaceCredentialsModel
	diags.Append(configCreds.As(ctx, &creds, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || creds.PatWo.IsNull() || creds.PatWo.IsUnknown() {
		return "", false, diags
	}
	pat := creds.PatWo.ValueString()
	if strings.TrimSpace(pat) == "" {
		return "", false, diags
	}
	return pat, true, diags
}

func resolveCreateCredentials(ctx context.Context, plan, config PluginMarketplaceResourceModel) (*client.PluginMarketplaceCredentials, diag.Diagnostics) {
	var diags diag.Diagnostics
	if plan.Credentials.IsNull() || plan.Credentials.IsUnknown() {
		return nil, diags
	}

	var planCreds PluginMarketplaceCredentialsModel
	diags.Append(plan.Credentials.As(ctx, &planCreds, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	switch planCreds.AuthMethod.ValueString() {
	case "host-default":
		return &client.PluginMarketplaceCredentials{AuthMethod: "host-default"}, diags
	case "pat":
		pat, ok, d := readConfigPatWo(ctx, config.Credentials)
		diags.Append(d...)
		if diags.HasError() {
			return nil, diags
		}
		if !ok {
			diags.AddAttributeError(
				path.Root("credentials").AtName("pat_wo"),
				"Missing Required pat_wo",
				"Attribute `credentials.pat_wo` must be set to a non-blank token when creating a plugin marketplace with `credentials.auth_method = \"pat\"`.",
			)
			return nil, diags
		}
		return &client.PluginMarketplaceCredentials{AuthMethod: "pat", PAT: pat}, diags
	default:
		return nil, diags
	}
}

func resolveUpdateCredentials(ctx context.Context, prior, plan, config PluginMarketplaceResourceModel) (*client.PluginMarketplaceCredentials, diag.Diagnostics) {
	var diags diag.Diagnostics

	if plan.Credentials.IsNull() || plan.Credentials.IsUnknown() {
		// Clearing previously configured credentials requires sending explicit {authMethod: "host-default"}.
		// When credentials were never managed in prior state, omit credentials so out-of-band secrets stay intact.
		if !prior.Credentials.IsNull() && !prior.Credentials.IsUnknown() {
			return &client.PluginMarketplaceCredentials{AuthMethod: "host-default"}, diags
		}
		return nil, diags
	}

	var planCreds PluginMarketplaceCredentialsModel
	diags.Append(plan.Credentials.As(ctx, &planCreds, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	if planCreds.AuthMethod.ValueString() == "host-default" {
		return &client.PluginMarketplaceCredentials{AuthMethod: "host-default"}, diags
	}

	// auth_method == "pat": omit credentials on metadata-only updates when prior already used pat
	// with the same pat_wo_version and source_url did not change, so the server preserves the stored PAT.
	sourceURLUnchanged := !prior.SourceURL.IsNull() && !prior.SourceURL.IsUnknown() &&
		prior.SourceURL.ValueString() == plan.SourceURL.ValueString()
	if sourceURLUnchanged && !prior.Credentials.IsNull() && !prior.Credentials.IsUnknown() {
		var priorCreds PluginMarketplaceCredentialsModel
		diags.Append(prior.Credentials.As(ctx, &priorCreds, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return nil, diags
		}
		if priorCreds.AuthMethod.ValueString() == "pat" &&
			!priorCreds.PatWoVersion.IsNull() && !planCreds.PatWoVersion.IsNull() &&
			priorCreds.PatWoVersion.ValueInt64() == planCreds.PatWoVersion.ValueInt64() {
			return nil, diags
		}
	}

	pat, ok, d := readConfigPatWo(ctx, config.Credentials)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}
	if !ok {
		diags.AddAttributeError(
			path.Root("credentials").AtName("pat_wo"),
			"Missing Required pat_wo",
			"Attribute `credentials.pat_wo` must be set to a non-blank token when enabling PAT auth, rotating `credentials.pat_wo_version`, or changing `source_url` with PAT auth.",
		)
		return nil, diags
	}
	return &client.PluginMarketplaceCredentials{AuthMethod: "pat", PAT: pat}, diags
}

func (r *PluginMarketplaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PluginMarketplaceResourceModel
	var config PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	creds, d := resolveCreateCredentials(ctx, plan, config)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	props, diags := toAPIProperties(ctx, plan, creds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent plugin marketplace", map[string]any{"name": name})

	created, err := r.client.CreatePluginMarketplace(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Plugin Marketplace Already Exists",
				fmt.Sprintf("A plugin marketplace named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_plugin_marketplace.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Plugin Marketplace",
			err.Error(),
		)
		return
	}

	state, d := fromAPIEnvelope(ctx, created, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PluginMarketplaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent plugin marketplace", map[string]any{"name": name})

	env, err := r.client.GetPluginMarketplace(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Plugin Marketplace Not Found",
				fmt.Sprintf("Plugin marketplace %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Plugin Marketplace",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Plugin marketplace", "sreagent_plugin_marketplace", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *PluginMarketplaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var prior PluginMarketplaceResourceModel
	var plan PluginMarketplaceResourceModel
	var config PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	creds, d := resolveUpdateCredentials(ctx, prior, plan, config)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	props, diags := toAPIProperties(ctx, plan, creds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent plugin marketplace", map[string]any{"name": name})

	updated, err := r.client.UpdatePluginMarketplace(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Plugin Marketplace",
			err.Error(),
		)
		return
	}

	newState, d := fromAPIEnvelope(ctx, updated, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *PluginMarketplaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Plugin marketplace", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent plugin marketplace", map[string]any{"name": name})

	if err := r.client.DeletePluginMarketplace(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Plugin Marketplace",
			err.Error(),
		)
		return
	}
}

func (r *PluginMarketplaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "plugin marketplace"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
