// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package knowledge_file

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	tfpath "github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const defaultKnowledgeFileContentType = "application/octet-stream"

// knowledgeFileContentTypes maps the file extensions that Knowledge settings indexes to the
// content type the az sre CLI and portal send for each.
var knowledgeFileContentTypes = map[string]string{
	".md":         "text/markdown",
	".txt":        "text/plain",
	".pdf":        "application/pdf",
	".docx":       "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pptx":       "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".xlsx":       "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".doc":        "application/msword",
	".ppt":        "application/vnd.ms-powerpoint",
	".xls":        "application/vnd.ms-excel",
	".png":        "image/png",
	".jpg":        "image/jpeg",
	".jpeg":       "image/jpeg",
	".gif":        "image/gif",
	".webp":       "image/webp",
	".bmp":        "image/bmp",
	".tiff":       "image/tiff",
	".tif":        "image/tiff",
	".json":       "application/json",
	".csv":        "text/csv",
	".log":        "text/plain",
	".yaml":       "application/yaml",
	".yml":        "application/yaml",
	".xml":        "application/xml",
	".ini":        "text/plain",
	".conf":       "text/plain",
	".cfg":        "text/plain",
	".config":     "text/plain",
	".properties": "text/plain",
}

var fileNamePattern = regexp.MustCompile(`^[^/\\]+$`)

func fileExtension(fileName string) string {
	return strings.ToLower(path.Ext(fileName))
}

func isIndexedFileName(fileName string) bool {
	_, ok := knowledgeFileContentTypes[fileExtension(fileName)]
	return ok
}

func contentTypeForFileName(fileName string) string {
	if ct, ok := knowledgeFileContentTypes[fileExtension(fileName)]; ok {
		return ct
	}
	return defaultKnowledgeFileContentType
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type base64Validator struct{}

func (v base64Validator) Description(_ context.Context) string {
	return "value must be standard base64-encoded data"
}

func (v base64Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v base64Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Base64 Content", fmt.Sprintf("Attribute %s must be standard base64-encoded data (for example from filebase64()): %s.", req.Path, err))
	}
}

// configuredContentBytes returns the bytes that Terraform uploads for the configured content.
// known is false when the content is unknown during planning.
func configuredContentBytes(content, contentBase64 types.String) (data []byte, known bool, err error) {
	switch {
	case content.IsUnknown() || contentBase64.IsUnknown():
		return nil, false, nil
	case !content.IsNull():
		return []byte(content.ValueString()), true, nil
	case !contentBase64.IsNull():
		decoded, decodeErr := base64.StdEncoding.DecodeString(contentBase64.ValueString())
		if decodeErr != nil {
			return nil, false, decodeErr
		}
		return decoded, true, nil
	default:
		return nil, false, nil
	}
}

type defaultFileNameToName struct{}

func (m defaultFileNameToName) Description(_ context.Context) string {
	return "Defaults file_name to name when file_name is omitted."
}

func (m defaultFileNameToName) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m defaultFileNameToName) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var name types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, tfpath.Root("name"), &name)...)
	if resp.Diagnostics.HasError() || name.IsUnknown() {
		return
	}
	resp.PlanValue = name
}

type defaultContentTypeFromFileName struct{}

func (m defaultContentTypeFromFileName) Description(_ context.Context) string {
	return "Derives content_type from the file_name extension when content_type is omitted."
}

func (m defaultContentTypeFromFileName) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m defaultContentTypeFromFileName) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var fileName, name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, tfpath.Root("file_name"), &fileName)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, tfpath.Root("name"), &name)...)
	if resp.Diagnostics.HasError() {
		return
	}
	effective := fileName
	if effective.IsNull() {
		effective = name
	}
	if effective.IsUnknown() {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = types.StringValue(contentTypeForFileName(effective.ValueString()))
}

type contentSHA256FromConfig struct{}

func (m contentSHA256FromConfig) Description(_ context.Context) string {
	return "Computes content_sha256 from the configured content or content_base64."
}

func (m contentSHA256FromConfig) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m contentSHA256FromConfig) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var content, contentBase64 types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, tfpath.Root("content"), &content)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, tfpath.Root("content_base64"), &contentBase64)...)
	if resp.Diagnostics.HasError() {
		return
	}
	data, known, err := configuredContentBytes(content, contentBase64)
	if err != nil || !known {
		resp.PlanValue = types.StringUnknown()
		return
	}
	resp.PlanValue = types.StringValue(sha256Hex(data))
}

func knowledgeFileNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("knowledge file"),
	}
}

func knowledgeFileResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a knowledge file (a `KnowledgeFile` connector) on an Azure SRE Agent data-plane instance. The agent indexes uploaded files for semantic search. This resource only manages connectors whose `dataConnectorType` is `KnowledgeFile`.\n\nThe SRE Agent never returns file content, so Terraform stores `content` or `content_base64` and its SHA-256 in state. Terraform detects an out-of-band re-upload through the server `lastModifiedAt` timestamp and re-uploads the configured content on the next apply. The agent documents a limit of 16 MB per file.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique knowledge file (connector) name used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Names are matched case-insensitively. `az sre knowledge create` accepts only 2 to 32 letters, digits, and hyphens for new names. Changing this forces a new knowledge file to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: knowledgeFileNameValidators(),
			},
			"file_name": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "File name shown in the Azure SRE Agent portal, including the extension (for example `runbook.md`). Defaults to `name`. The extension selects the default `content_type`. Changing the extension replaces the file so the search index uses the new format. Renaming the file without changing the extension updates it in place. The agent indexes only `.md`, `.txt`, `.pdf`, `.docx`, `.pptx`, `.xlsx`, `.doc`, `.ppt`, `.xls`, `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp`, `.bmp`, `.tiff`, `.tif`, `.json`, `.csv`, `.log`, `.yaml`, `.yml`, `.xml`, `.ini`, `.conf`, `.cfg`, `.config`, and `.properties` files. Other extensions upload successfully but produce a plan warning because the agent does not index them. To index a source file, add `.txt` to its name (for example `main.tf.txt`).",
				PlanModifiers: []planmodifier.String{
					defaultFileNameToName{},
					stringplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							if !req.PlanValue.IsUnknown() && !req.PlanValue.IsNull() && !req.StateValue.IsNull() {
								resp.RequiresReplace = fileExtension(req.PlanValue.ValueString()) != fileExtension(req.StateValue.ValueString())
							}
						},
						"Changing the file extension requires replacement.",
						"Changing the file extension requires replacement.",
					),
				},
				Validators: []validator.String{
					validators.NonBlankString(),
					stringvalidator.RegexMatches(fileNamePattern, "must not contain path separators"),
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Human-readable description of the file. Remove it to clear the stored description.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"content": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "UTF-8 text content to upload (for example `file(\"${path.module}/runbook.md\")`). Exactly one of `content` or `content_base64` is required.",
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(tfpath.MatchRoot("content"), tfpath.MatchRoot("content_base64")),
				},
			},
			"content_base64": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Base64-encoded binary content to upload, for files such as `.pdf` or `.docx` (for example `filebase64(\"${path.module}/guide.pdf\")`). Exactly one of `content` or `content_base64` is required.",
				Validators: []validator.String{
					base64Validator{},
				},
			},
			"content_type": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "MIME type stored with the file. Defaults to the type matching the `file_name` extension (for example `text/markdown` for `.md`), or `application/octet-stream` for other extensions.",
				PlanModifiers: []planmodifier.String{
					defaultContentTypeFromFileName{},
				},
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"content_sha256": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hex-encoded SHA-256 of the uploaded bytes. Terraform computes this value because the SRE Agent does not return file content or a hash.",
				PlanModifiers: []planmodifier.String{
					contentSHA256FromConfig{},
				},
			},
			"file_size": rschema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Size in bytes of the stored file, as reported by the SRE Agent.",
			},
			"created_at": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only UTC timestamp of the first upload, recorded by the SRE Agent data plane.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_modified_at": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only UTC timestamp of the latest upload, recorded by the SRE Agent data plane.",
			},
		},
	}
}
