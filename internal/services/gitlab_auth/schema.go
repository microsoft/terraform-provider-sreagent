// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package gitlab_auth

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	idDescription        = "The agent's single GitLab credential has the ID `default`."
	authTypeDescription  = "Authentication method of the stored credential, as reported by the server (for example `Pat`)."
	expiresOnDescription = "Expiration time of the token in UTC, or null when the token does not expire."
)

// keepUnlessTokenRotates keeps the prior value unless pat_wo_version changes, because a new token has a new expiration.
type keepUnlessTokenRotates struct{}

func (keepUnlessTokenRotates) Description(context.Context) string {
	return "Keeps the prior value unless pat_wo_version changes."
}

func (m keepUnlessTokenRotates) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepUnlessTokenRotates) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var prior, planned types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("pat_wo_version"), &prior)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("pat_wo_version"), &planned)...)
	if !resp.Diagnostics.HasError() && !planned.IsUnknown() && prior.Equal(planned) {
		resp.PlanValue = req.StateValue
	}
}

func gitLabAuthResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Manages the token an Azure SRE Agent uses to read private repositories on GitLab.com. Self-managed GitLab instances are not supported.\n\n" +
			"Each agent stores one GitLab credential. If the agent already has one, import it before you apply. Destroying this resource removes the credential from the agent without revoking the token in GitLab.",
		Attributes: map[string]rschema.Attribute{
			"id": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: idDescription,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"pat_wo": rschema.StringAttribute{
				Required:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "GitLab personal access token with the `read_api` and `read_repository` scopes. Prefer a service account. Use an ephemeral variable to keep the token out of saved plans and state.",
				Validators:          []validator.String{validators.NonBlankString()},
			},
			"pat_wo_version": rschema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Start at `1`. Increment this number when you rotate the token because Terraform cannot detect changes to `pat_wo`.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"auth_type": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: authTypeDescription,
				PlanModifiers:       []planmodifier.String{keepUnlessTokenRotates{}},
			},
			"expires_on": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: expiresOnDescription,
				PlanModifiers:       []planmodifier.String{keepUnlessTokenRotates{}},
			},
		},
	}
}

func gitLabAuthDataSourceSchema() dschema.Schema {
	return dschema.Schema{
		MarkdownDescription: "Reads the status of the agent's GitLab.com credential without returning the token. If no credential exists, `configured` is `false` and `id` remains `default`. All other attributes are null.",
		Attributes: map[string]dschema.Attribute{
			"id":              dschema.StringAttribute{Computed: true, MarkdownDescription: idDescription},
			"configured":      dschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the agent has a GitLab credential."},
			"auth_type":       dschema.StringAttribute{Computed: true, MarkdownDescription: authTypeDescription},
			"expires_on":      dschema.StringAttribute{Computed: true, MarkdownDescription: expiresOnDescription},
			"is_healthy":      dschema.BoolAttribute{Computed: true, MarkdownDescription: "Result of the last credential check, or null when no check has run."},
			"last_error":      dschema.StringAttribute{Computed: true, MarkdownDescription: "Error from the last credential check, or null when it succeeded."},
			"last_checked_at": dschema.StringAttribute{Computed: true, MarkdownDescription: "Time of the last credential check in UTC."},
		},
	}
}
