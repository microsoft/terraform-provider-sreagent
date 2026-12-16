// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*RepositoryResource)(nil)
	_ resource.ResourceWithConfigure      = (*RepositoryResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*RepositoryResource)(nil)
	_ resource.ResourceWithValidateConfig = (*RepositoryResource)(nil)
	_ resource.ResourceWithImportState    = (*RepositoryResource)(nil)
)

// RepositoryResource manages sreagent_repository resources on the SRE Agent data plane.
type RepositoryResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_repository resource.
func NewResource() resource.Resource {
	return &RepositoryResource{}
}

func (r *RepositoryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_repository"
}

func (r *RepositoryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = repositoryResourceSchema()
}

func (r *RepositoryResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *RepositoryResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config RepositoryResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.AutoRegisterSkills.IsNull() && !config.AutoRegisterSkills.IsUnknown() && config.AutoRegisterSkills.ValueBool() {
		if !config.SparseCheckoutPaths.IsNull() && !config.SparseCheckoutPaths.IsUnknown() && len(config.SparseCheckoutPaths.Elements()) > 0 {
			resp.Diagnostics.AddAttributeError(
				path.Root("auto_register_skills"),
				"Conflicting auto_register_skills and sparse_checkout_paths",
				`Attribute "auto_register_skills" cannot be true when "sparse_checkout_paths" is non-empty because the SRE Agent data plane does not support skill auto-registration on sparse-checkout repositories.`,
			)
		}
	}
}

func (r *RepositoryResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Repository", "sreagent_repository")
}

func feedCredentialsEqual(a, b []RepositoryFeedCredentialModel) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].OrgName.ValueString() != b[i].OrgName.ValueString() ||
			a[i].FeedURL.ValueString() != b[i].FeedURL.ValueString() ||
			a[i].FeedType.ValueString() != b[i].FeedType.ValueString() ||
			a[i].SourceName.IsNull() != b[i].SourceName.IsNull() ||
			a[i].SourceName.ValueString() != b[i].SourceName.ValueString() ||
			a[i].PatWoVersion.ValueInt64() != b[i].PatWoVersion.ValueInt64() {
			return false
		}
	}
	return true
}

func resolveCreateFeedCredentials(ctx context.Context, plan, config RepositoryResourceModel) (*[]client.RepositoryFeedCredential, diag.Diagnostics) {
	var diags diag.Diagnostics
	if plan.FeedCredentials.IsNull() || plan.FeedCredentials.IsUnknown() {
		return nil, diags
	}

	var planFeeds []RepositoryFeedCredentialModel
	diags.Append(plan.FeedCredentials.ElementsAs(ctx, &planFeeds, false)...)
	if diags.HasError() || len(planFeeds) == 0 {
		return nil, diags
	}

	var configFeeds []RepositoryFeedCredentialModel
	if !config.FeedCredentials.IsNull() && !config.FeedCredentials.IsUnknown() {
		diags.Append(config.FeedCredentials.ElementsAs(ctx, &configFeeds, false)...)
		if diags.HasError() {
			return nil, diags
		}
	}

	out := make([]client.RepositoryFeedCredential, 0, len(planFeeds))
	for i, pf := range planFeeds {
		var pat string
		if i < len(configFeeds) && !configFeeds[i].PatWo.IsNull() && !configFeeds[i].PatWo.IsUnknown() {
			pat = configFeeds[i].PatWo.ValueString()
		}
		if strings.TrimSpace(pat) == "" {
			diags.AddAttributeError(
				path.Root("feed_credentials").AtListIndex(i).AtName("pat_wo"),
				"Missing Required Feed Credential pat_wo",
				"Attribute `pat_wo` must be set to a non-blank token for every `feed_credentials` entry on create.",
			)
			continue
		}
		out = append(out, client.RepositoryFeedCredential{
			OrgName:    pf.OrgName.ValueString(),
			FeedURL:    pf.FeedURL.ValueString(),
			FeedType:   pf.FeedType.ValueString(),
			SourceName: tfconv.OptionalStringPtr(pf.SourceName),
			PAT:        pat,
		})
	}
	if diags.HasError() {
		return nil, diags
	}
	return &out, diags
}

func resolveUpdateFeedCredentials(ctx context.Context, prior, plan, config RepositoryResourceModel) (*[]client.RepositoryFeedCredential, diag.Diagnostics) {
	var diags diag.Diagnostics

	var priorFeeds []RepositoryFeedCredentialModel
	if !prior.FeedCredentials.IsNull() && !prior.FeedCredentials.IsUnknown() {
		diags.Append(prior.FeedCredentials.ElementsAs(ctx, &priorFeeds, false)...)
		if diags.HasError() {
			return nil, diags
		}
	}

	var planFeeds []RepositoryFeedCredentialModel
	if !plan.FeedCredentials.IsNull() && !plan.FeedCredentials.IsUnknown() {
		diags.Append(plan.FeedCredentials.ElementsAs(ctx, &planFeeds, false)...)
		if diags.HasError() {
			return nil, diags
		}
	}

	// Neither prior nor plan manages feed credentials: omit so out-of-band entries stay intact.
	if len(priorFeeds) == 0 && len(planFeeds) == 0 {
		return nil, diags
	}

	// Clearing previously configured feed credentials sends an explicit empty array [].
	if len(priorFeeds) > 0 && len(planFeeds) == 0 {
		empty := []client.RepositoryFeedCredential{}
		return &empty, diags
	}

	// Metadata-only repository update with unchanged feed_credentials: omit feedCredentials on PUT
	// so the server preserves stored feed PATs without resending them.
	if feedCredentialsEqual(priorFeeds, planFeeds) {
		return nil, diags
	}

	var configFeeds []RepositoryFeedCredentialModel
	if !config.FeedCredentials.IsNull() && !config.FeedCredentials.IsUnknown() {
		diags.Append(config.FeedCredentials.ElementsAs(ctx, &configFeeds, false)...)
		if diags.HasError() {
			return nil, diags
		}
	}

	priorVersionByURL := make(map[string]int64, len(priorFeeds))
	for _, pf := range priorFeeds {
		priorVersionByURL[strings.ToLower(pf.FeedURL.ValueString())] = pf.PatWoVersion.ValueInt64()
	}

	out := make([]client.RepositoryFeedCredential, 0, len(planFeeds))
	for i, pf := range planFeeds {
		prevVer, existed := priorVersionByURL[strings.ToLower(pf.FeedURL.ValueString())]
		needsPAT := !existed || prevVer != pf.PatWoVersion.ValueInt64()

		var pat string
		if needsPAT {
			if i < len(configFeeds) && !configFeeds[i].PatWo.IsNull() && !configFeeds[i].PatWo.IsUnknown() {
				pat = configFeeds[i].PatWo.ValueString()
			}
			if strings.TrimSpace(pat) == "" {
				diags.AddAttributeError(
					path.Root("feed_credentials").AtListIndex(i).AtName("pat_wo"),
					"Missing Required Feed Credential pat_wo",
					"Attribute `pat_wo` must be set to a non-blank token when adding a `feed_credentials` entry or incrementing `pat_wo_version`.",
				)
				continue
			}
		}
		// When needsPAT is false, pat stays "" so the server preserves the stored PAT for the same feedUrl.
		out = append(out, client.RepositoryFeedCredential{
			OrgName:    pf.OrgName.ValueString(),
			FeedURL:    pf.FeedURL.ValueString(),
			FeedType:   pf.FeedType.ValueString(),
			SourceName: tfconv.OptionalStringPtr(pf.SourceName),
			PAT:        pat,
		})
	}
	if diags.HasError() {
		return nil, diags
	}
	return &out, diags
}

func (r *RepositoryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan RepositoryResourceModel
	var config RepositoryResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	feedCreds, d := resolveCreateFeedCredentials(ctx, plan, config)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	props, diags := toAPIProperties(ctx, plan, feedCreds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent repository", map[string]any{"name": name})

	created, err := r.client.CreateRepository(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Repository Already Exists",
				fmt.Sprintf("A repository named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_repository.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Repository",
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

func (r *RepositoryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state RepositoryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent repository", map[string]any{"name": name})

	env, err := r.client.GetRepository(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Repository Not Found",
				fmt.Sprintf("Repository %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Repository",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Repository", "sreagent_repository", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *RepositoryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var prior RepositoryResourceModel
	var plan RepositoryResourceModel
	var config RepositoryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()

	feedCreds, d := resolveUpdateFeedCredentials(ctx, prior, plan, config)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	props, diags := toAPIProperties(ctx, plan, feedCreds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent repository", map[string]any{"name": name})

	updated, err := r.client.UpdateRepository(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Repository",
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

func (r *RepositoryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state RepositoryResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Repository", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent repository", map[string]any{"name": name})

	if err := r.client.DeleteRepository(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Repository",
			err.Error(),
		)
		return
	}
}

func (r *RepositoryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "repository"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
