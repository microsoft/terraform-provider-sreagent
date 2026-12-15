// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	defaultPythonToolMode             = "Auto"
	defaultPythonParameterType        = "string"
	defaultPythonTimeoutSeconds int64 = 120
	minPythonTimeoutSeconds     int64 = 1
)

func pythonToolNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("python tool"),
	}
}

func nonBlankStringSetValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(validators.NonBlankString()),
	}
}

func pythonToolResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a custom Python function tool (`PythonFunctionTool`) on an Azure SRE Agent data-plane instance. All tool resources share the `/api/v2/extendedAgent/tools` name namespace, so tool names must be unique across Python tools, link tools, and other extended agent tools. Do not hardcode secrets, tokens, or passwords in `function_code` because Terraform stores it in plaintext in state.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique tool identifier used in the `/api/v2/extendedAgent/tools` API path (shared across all tool types). Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Tool names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new Python tool to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: pythonToolNameValidators(),
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description explaining when the agent should use this Python tool.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"function_code": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Inline Python source code executed by the tool. Use Terraform's `file(\"${path.module}/...\")` function to load code from disk. Do not hardcode secrets, tokens, or passwords in `function_code` because Terraform state stores this attribute in plaintext.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"parameters": rschema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Ordered list of input parameters accepted by the Python function. Parameter `name` values must be unique.",
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"name": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Unique parameter name passed to the Python function.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"type": rschema.StringAttribute{
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(defaultPythonParameterType),
							MarkdownDescription: "JSON Schema parameter type (for example `string`, `integer`, `number`, `boolean`, `array`, or `object`). Defaults to `string`.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"description": rschema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Optional human-readable description of the parameter.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"required": rschema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							MarkdownDescription: "Whether the parameter is required when invoking the tool. Defaults to `false`.",
						},
					},
				},
			},
			"timeout_seconds": rschema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultPythonTimeoutSeconds),
				MarkdownDescription: "Execution timeout in seconds (must be at least `1`). Defaults to `120`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(minPythonTimeoutSeconds),
				},
			},
			"dependencies": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Optional unordered set of pip package requirements installed for the Python function (for example `requests>=2.31.0` or `pyyaml`).",
				Validators:          nonBlankStringSetValidators(),
			},
			"auth_enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether Microsoft Entra managed identity authentication is enabled for the Python tool. Defaults to `false`.",
			},
			"auth_scopes": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Optional unordered set of Microsoft Entra OAuth2 scopes requested when `auth_enabled` is `true` (for example `https://management.azure.com/.default`).",
				Validators:          nonBlankStringSetValidators(),
			},
			"tool_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultPythonToolMode),
				MarkdownDescription: "Invocation approval mode: `Auto` (invoke automatically) or `Manual` (require user approval). Defaults to `Auto`.",
				Validators: []validator.String{
					stringvalidator.OneOf("Auto", "Manual"),
				},
			},
		},
	}
}
