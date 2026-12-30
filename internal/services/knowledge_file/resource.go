// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package knowledge_file

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*KnowledgeFileResource)(nil)
	_ resource.ResourceWithConfigure      = (*KnowledgeFileResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*KnowledgeFileResource)(nil)
	_ resource.ResourceWithImportState    = (*KnowledgeFileResource)(nil)
	_ resource.ResourceWithValidateConfig = (*KnowledgeFileResource)(nil)
)

// KnowledgeFileResource manages sreagent_knowledge_file resources on the SRE Agent data plane.
type KnowledgeFileResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_knowledge_file resource.
func NewResource() resource.Resource {
	return &KnowledgeFileResource{}
}

func (r *KnowledgeFileResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_knowledge_file"
}

func (r *KnowledgeFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = knowledgeFileResourceSchema()
}

func (r *KnowledgeFileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *KnowledgeFileResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var name, fileName types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("file_name"), &fileName)...)
	if resp.Diagnostics.HasError() {
		return
	}
	attr, effective := path.Root("file_name"), fileName
	if effective.IsNull() {
		attr, effective = path.Root("name"), name
	}
	if effective.IsNull() || effective.IsUnknown() || isIndexedFileName(effective.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeWarning(
		attr,
		"Knowledge File Type Not Indexed",
		fmt.Sprintf("The SRE Agent accepts %q but does not index %q files, so the agent will not find its content. Use a supported extension such as .md or .txt (see the file_name description).", effective.ValueString(), fileExtension(effective.ValueString())),
	)
}

func (r *KnowledgeFileResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Knowledge file", "sreagent_knowledge_file")
	if resp.Diagnostics.HasError() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || resp.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	// Every update re-uploads the file, so the server recomputes its size and modification time.
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("file_size"), types.Int64Unknown())...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("last_modified_at"), types.StringUnknown())...)
}

func addTypeMismatchError(diags *diag.Diagnostics, err error) {
	diags.AddError(
		"Connector Is Not a Knowledge File",
		fmt.Sprintf("%s. sreagent_knowledge_file manages only connectors whose dataConnectorType is %q. Use another name, or manage this connector with the tool that created it.", err, client.KnowledgeFileConnectorType),
	)
}

func (r *KnowledgeFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KnowledgeFileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, err := toAPIProperties(plan)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("content_base64"), "Invalid Base64 Content", err.Error())
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent knowledge file", map[string]any{"name": name})

	created, err := r.client.CreateKnowledgeFile(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Knowledge File Already Exists",
				fmt.Sprintf("A connector named %q already exists on this SRE Agent (knowledge files share the /api/v2/extendedAgent/connectors namespace with other connectors). Choose another name, or if it is a KnowledgeFile connector import it into Terraform state (for example: `terraform import sreagent_knowledge_file.<resource_name> %s`).", name, name),
			)
			return
		}
		detail := err.Error()
		// The pre-flight GET found no connector, so one that exists now came from this request.
		if _, getErr := r.client.GetKnowledgeFile(ctx, name); getErr == nil {
			detail += fmt.Sprintf("\n\nThe agent saved the knowledge file before it returned this error. Import it before you apply again: `terraform import sreagent_knowledge_file.<resource_name> %s`.", name)
		}
		resp.Diagnostics.AddError(
			"Unable to Create Knowledge File",
			detail,
		)
		return
	}

	state := fromAPIEnvelope(created, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *KnowledgeFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KnowledgeFileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent knowledge file", map[string]any{"name": name})

	env, err := r.client.GetKnowledgeFile(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Knowledge File Not Found",
				fmt.Sprintf("Knowledge file %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		if client.IsKnowledgeFileTypeMismatch(err) {
			addTypeMismatchError(&resp.Diagnostics, err)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Knowledge File",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Knowledge file", "sreagent_knowledge_file", name, env.Properties.Detail()) {
		return
	}

	refreshed := fromAPIEnvelope(env, state)
	if !state.ContentSHA256.Equal(refreshed.ContentSHA256) {
		tflog.Info(ctx, "SRE Agent knowledge file was re-uploaded outside Terraform", map[string]any{"name": name})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *KnowledgeFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan KnowledgeFileResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, err := toAPIProperties(plan)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("content_base64"), "Invalid Base64 Content", err.Error())
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent knowledge file", map[string]any{"name": name})

	updated, err := r.client.UpdateKnowledgeFile(ctx, name, props)
	if err != nil {
		if client.IsKnowledgeFileTypeMismatch(err) {
			addTypeMismatchError(&resp.Diagnostics, err)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Update Knowledge File",
			err.Error(),
		)
		return
	}

	newState := fromAPIEnvelope(updated, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *KnowledgeFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KnowledgeFileResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Knowledge file", name) || resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent knowledge file", map[string]any{"name": name})

	if err := r.client.DeleteKnowledgeFile(ctx, name); err != nil {
		if client.IsKnowledgeFileTypeMismatch(err) {
			addTypeMismatchError(&resp.Diagnostics, err)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Delete Knowledge File",
			err.Error(),
		)
		return
	}
}

func (r *KnowledgeFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "knowledge file"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
