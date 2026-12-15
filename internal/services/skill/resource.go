// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*SkillResource)(nil)
	_ resource.ResourceWithConfigure      = (*SkillResource)(nil)
	_ resource.ResourceWithImportState    = (*SkillResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*SkillResource)(nil)
	_ resource.ResourceWithValidateConfig = (*SkillResource)(nil)
)

// SkillResource manages sreagent_skill resources on the SRE Agent data plane.
type SkillResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_skill resource.
func NewResource() resource.Resource {
	return &SkillResource{}
}

func (r *SkillResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_skill"
}

func (r *SkillResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = skillResourceSchema()
}

func (r *SkillResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *SkillResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg SkillResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if cfg.AdditionalFiles.IsNull() || cfg.AdditionalFiles.IsUnknown() {
		return
	}

	var files []SkillAdditionalFileModel
	resp.Diagnostics.Append(cfg.AdditionalFiles.ElementsAs(ctx, &files, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	seenPaths := make(map[string]struct{}, len(files))
	for _, f := range files {
		if f.FilePath.IsNull() || f.FilePath.IsUnknown() {
			continue
		}
		fp := f.FilePath.ValueString()
		if _, dup := seenPaths[fp]; dup {
			resp.Diagnostics.AddAttributeError(
				path.Root("additional_files"),
				"Duplicate Additional File Path",
				fmt.Sprintf("additional_files contains duplicate file_path %q. Each entry must have a unique file_path.", fp),
			)
		}
		seenPaths[fp] = struct{}{}
	}
}

func (r *SkillResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Skill", "sreagent_skill")
}

func (r *SkillResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SkillResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent skill", map[string]any{"name": name})

	created, err := r.client.CreateSkill(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Skill Already Exists",
				fmt.Sprintf("A skill named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_skill.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Skill",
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

func (r *SkillResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SkillResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent skill", map[string]any{"name": name})

	env, err := r.client.GetSkill(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Skill Not Found",
				fmt.Sprintf("Skill %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Skill",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Skill", "sreagent_skill", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *SkillResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SkillResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent skill", map[string]any{"name": name})

	updated, err := r.client.UpdateSkill(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Skill",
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

func (r *SkillResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SkillResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Skill", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent skill", map[string]any{"name": name})

	if err := r.client.DeleteSkill(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Skill",
			err.Error(),
		)
		return
	}
}

func (r *SkillResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "skill"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
