// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

func skillNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("skill"),
	}
}

func skillResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a custom skill on an Azure SRE Agent data-plane instance.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique skill identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Skill names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new skill to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: skillNameValidators(),
			},
			"description": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Human-readable description explaining when and how the agent should use this skill.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"skill_content": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Primary Markdown instruction body (`SKILL.md`) for the skill.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"tools": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of tool names made available to the skill.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validators.NonBlankString()),
				},
			},
			"additional_files": rschema.SetNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Supplementary UTF-8 files bundled alongside the skill. Each entry must specify a unique relative POSIX `file_path` and UTF-8 `content` (use Terraform's `file(\"${path.module}/...\")` function to load files from disk).",
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"file_path": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Relative POSIX path of the file inside the skill bundle (for example `references/checklist.md`). Must not start or end with `/`, contain `\\`, or include `.` or `..` path segments.",
							Validators: []validator.String{
								relativePOSIXPathValidator{},
							},
						},
						"content": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Inline UTF-8 file content. Use `file(\"${path.module}/...\")` to read content from a local file.",
						},
					},
				},
			},
		},
	}
}

type relativePOSIXPathValidator struct{}

func (v relativePOSIXPathValidator) Description(_ context.Context) string {
	return "value must be a normalized relative POSIX file path"
}

func (v relativePOSIXPathValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v relativePOSIXPathValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	val := req.ConfigValue.ValueString()
	if err := validateRelativePOSIXPath(val); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid File Path",
			err.Error(),
		)
	}
}

func validateRelativePOSIXPath(p string) error {
	if strings.TrimSpace(p) == "" {
		return fmt.Errorf("file_path must not be empty")
	}
	if strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return fmt.Errorf("file_path %q must be a relative POSIX path without a leading or trailing '/'", p)
	}
	if strings.Contains(p, `\`) {
		return fmt.Errorf("file_path %q must use POSIX forward slashes ('/') and must not contain '\\'", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("file_path %q contains an invalid path segment %q", p, seg)
		}
	}
	return nil
}
