// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package knowledge_file

import (
	"encoding/base64"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// KnowledgeFileResourceModel maps the sreagent_knowledge_file resource schema.
type KnowledgeFileResourceModel struct {
	Name           types.String `tfsdk:"name"`
	FileName       types.String `tfsdk:"file_name"`
	Description    types.String `tfsdk:"description"`
	Content        types.String `tfsdk:"content"`
	ContentBase64  types.String `tfsdk:"content_base64"`
	ContentType    types.String `tfsdk:"content_type"`
	ContentSHA256  types.String `tfsdk:"content_sha256"`
	FileSize       types.Int64  `tfsdk:"file_size"`
	CreatedAt      types.String `tfsdk:"created_at"`
	LastModifiedAt types.String `tfsdk:"last_modified_at"`
}

// KnowledgeFileDataSourceModel maps data.sreagent_knowledge_file.
type KnowledgeFileDataSourceModel struct {
	Name           types.String `tfsdk:"name"`
	FileName       types.String `tfsdk:"file_name"`
	Description    types.String `tfsdk:"description"`
	ContentType    types.String `tfsdk:"content_type"`
	FileSize       types.Int64  `tfsdk:"file_size"`
	CreatedAt      types.String `tfsdk:"created_at"`
	LastModifiedAt types.String `tfsdk:"last_modified_at"`
}

// toAPIProperties builds the upload payload. The file content is base64-encoded on the wire.
func toAPIProperties(plan KnowledgeFileResourceModel) (client.KnowledgeFileProperties, error) {
	data, _, err := configuredContentBytes(plan.Content, plan.ContentBase64)
	if err != nil {
		return client.KnowledgeFileProperties{}, err
	}
	fileName := plan.FileName.ValueString()
	if fileName == "" {
		fileName = plan.Name.ValueString()
	}
	contentType := plan.ContentType.ValueString()
	if contentType == "" {
		contentType = contentTypeForFileName(fileName)
	}
	return client.KnowledgeFileProperties{
		DataConnectorType: client.KnowledgeFileConnectorType,
		ExtendedProperties: client.KnowledgeFileExtendedProperties{
			FileName:    fileName,
			DisplayName: fileName,
			Description: plan.Description.ValueString(),
			ContentType: contentType,
			FileContent: base64.StdEncoding.EncodeToString(data),
		},
	}, nil
}

func fileNameFromAPI(env *client.KnowledgeFileEnvelope) string {
	ext := env.Properties.ExtendedProperties
	switch {
	case strings.TrimSpace(ext.DisplayName) != "":
		return ext.DisplayName
	case strings.TrimSpace(ext.MetadataFileName) != "":
		return ext.MetadataFileName
	default:
		return env.Name
	}
}

// fromAPIEnvelope maps a KnowledgeFile connector into resource state. The server never returns
// file content, so content, content_base64, and content_sha256 carry over from prior. When prior
// records a different lastModifiedAt, the file was re-uploaded outside Terraform, so
// content_sha256 is cleared to force the next plan to re-upload the configured content.
func fromAPIEnvelope(env *client.KnowledgeFileEnvelope, prior KnowledgeFileResourceModel) KnowledgeFileResourceModel {
	ext := env.Properties.ExtendedProperties
	contentSHA256 := prior.ContentSHA256
	priorModified := prior.LastModifiedAt
	if !priorModified.IsNull() && !priorModified.IsUnknown() && priorModified.ValueString() != "" && priorModified.ValueString() != ext.LastModifiedAt {
		contentSHA256 = types.StringNull()
	}
	return KnowledgeFileResourceModel{
		Name:           tfconv.PreserveCaseName(env.Name, prior.Name),
		FileName:       types.StringValue(fileNameFromAPI(env)),
		Description:    tfconv.NormalizeStringValue(ext.Description),
		Content:        prior.Content,
		ContentBase64:  prior.ContentBase64,
		ContentType:    tfconv.NormalizeStringValue(ext.ContentType),
		ContentSHA256:  contentSHA256,
		FileSize:       types.Int64PointerValue(ext.FileSize),
		CreatedAt:      tfconv.NormalizeStringValue(ext.CreatedAt),
		LastModifiedAt: tfconv.NormalizeStringValue(ext.LastModifiedAt),
	}
}

func mapEnvelopeToDataSourceModel(env *client.KnowledgeFileEnvelope) KnowledgeFileDataSourceModel {
	m := fromAPIEnvelope(env, KnowledgeFileResourceModel{
		Content:        types.StringNull(),
		ContentBase64:  types.StringNull(),
		ContentSHA256:  types.StringNull(),
		LastModifiedAt: types.StringNull(),
	})
	return KnowledgeFileDataSourceModel{
		Name:           m.Name,
		FileName:       m.FileName,
		Description:    m.Description,
		ContentType:    m.ContentType,
		FileSize:       m.FileSize,
		CreatedAt:      m.CreatedAt,
		LastModifiedAt: m.LastModifiedAt,
	}
}
