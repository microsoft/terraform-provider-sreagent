// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// ImportedSkillModel maps a single entry in imported_skills.
type ImportedSkillModel struct {
	SkillName         types.String `tfsdk:"skill_name"`
	SourceSkillName   types.String `tfsdk:"source_skill_name"`
	SourceSkillSubDir types.String `tfsdk:"source_skill_sub_dir"`
}

// McpConnectorStatusModel maps the point-in-time mcp_connector_status object on data sources.
type McpConnectorStatusModel struct {
	KnownStatus   types.Bool `tfsdk:"known_status"`
	Configured    types.List `tfsdk:"configured"`
	Missing       types.List `tfsdk:"missing"`
	SetupRequired types.Bool `tfsdk:"setup_required"`
}

// PluginInstallationResourceModel maps the sreagent_plugin_installation resource schema.
type PluginInstallationResourceModel struct {
	Name            types.String `tfsdk:"name"`
	MarketplaceName types.String `tfsdk:"marketplace_name"`
	PluginName      types.String `tfsdk:"plugin_name"`
	AutoUpdate      types.Bool   `tfsdk:"auto_update"`
	Description     types.String `tfsdk:"description"`
	Version         types.String `tfsdk:"version"`
	SourceType      types.String `tfsdk:"source_type"`
	SourceRepo      types.String `tfsdk:"source_repo"`
	SourceURL       types.String `tfsdk:"source_url"`
	SourceCommit    types.String `tfsdk:"source_commit"`
	ImportedSkills  types.List   `tfsdk:"imported_skills"`
}

// PluginInstallationDataSourceModel maps both data.sreagent_plugin_installation and items in
// data.sreagent_plugin_installations.plugin_installations.
type PluginInstallationDataSourceModel struct {
	Name               types.String `tfsdk:"name"`
	MarketplaceName    types.String `tfsdk:"marketplace_name"`
	PluginName         types.String `tfsdk:"plugin_name"`
	AutoUpdate         types.Bool   `tfsdk:"auto_update"`
	Description        types.String `tfsdk:"description"`
	Version            types.String `tfsdk:"version"`
	SourceType         types.String `tfsdk:"source_type"`
	SourceRepo         types.String `tfsdk:"source_repo"`
	SourceURL          types.String `tfsdk:"source_url"`
	SourceCommit       types.String `tfsdk:"source_commit"`
	ImportedSkills     types.List   `tfsdk:"imported_skills"`
	LastAutoUpdateAt   types.String `tfsdk:"last_auto_update_at"`
	AutoUpdateError    types.String `tfsdk:"auto_update_error"`
	AutoUpdateRef      types.String `tfsdk:"auto_update_ref"`
	McpConnectorStatus types.Object `tfsdk:"mcp_connector_status"`
}

// PluginInstallationsListDataSourceModel maps the data.sreagent_plugin_installations list data source schema.
type PluginInstallationsListDataSourceModel struct {
	PluginInstallations types.List `tfsdk:"plugin_installations"`
}

func importedSkillAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"skill_name":           types.StringType,
		"source_skill_name":    types.StringType,
		"source_skill_sub_dir": types.StringType,
	}
}

func importedSkillObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: importedSkillAttrTypes()}
}

func mcpConnectorStatusAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"known_status":   types.BoolType,
		"configured":     types.ListType{ElemType: types.StringType},
		"missing":        types.ListType{ElemType: types.StringType},
		"setup_required": types.BoolType,
	}
}

func pluginInstallationDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                 types.StringType,
		"marketplace_name":     types.StringType,
		"plugin_name":          types.StringType,
		"auto_update":          types.BoolType,
		"description":          types.StringType,
		"version":              types.StringType,
		"source_type":          types.StringType,
		"source_repo":          types.StringType,
		"source_url":           types.StringType,
		"source_commit":        types.StringType,
		"imported_skills":      types.ListType{ElemType: importedSkillObjectType()},
		"last_auto_update_at":  types.StringType,
		"auto_update_error":    types.StringType,
		"auto_update_ref":      types.StringType,
		"mcp_connector_status": types.ObjectType{AttrTypes: mcpConnectorStatusAttrTypes()},
	}
}

func pluginInstallationDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: pluginInstallationDataSourceAttrTypes()}
}

func importedSkillsFromAPI(ctx context.Context, raw []client.PluginInstallationImportedSkill) (types.List, diag.Diagnostics) {
	sorted := make([]client.PluginInstallationImportedSkill, len(raw))
	copy(sorted, raw)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SkillName != sorted[j].SkillName {
			return sorted[i].SkillName < sorted[j].SkillName
		}
		if sorted[i].SourceSkillName != sorted[j].SourceSkillName {
			return sorted[i].SourceSkillName < sorted[j].SourceSkillName
		}
		return sorted[i].SourceSkillSubDir < sorted[j].SourceSkillSubDir
	})

	items := make([]ImportedSkillModel, 0, len(sorted))
	for _, s := range sorted {
		items = append(items, ImportedSkillModel{
			SkillName:         types.StringValue(s.SkillName),
			SourceSkillName:   types.StringValue(s.SourceSkillName),
			SourceSkillSubDir: types.StringValue(s.SourceSkillSubDir),
		})
	}

	return types.ListValueFrom(ctx, importedSkillObjectType(), items)
}

func sortedStringList(ctx context.Context, vals []string) (types.List, diag.Diagnostics) {
	sorted := make([]string, len(vals))
	copy(sorted, vals)
	sort.Strings(sorted)
	return types.ListValueFrom(ctx, types.StringType, sorted)
}

func mcpConnectorStatusFromAPI(ctx context.Context, status *client.PluginInstallationMcpConnectorStatus) (types.Object, diag.Diagnostics) {
	if status == nil {
		return types.ObjectNull(mcpConnectorStatusAttrTypes()), nil
	}

	var diags diag.Diagnostics
	configured, d := sortedStringList(ctx, status.Configured)
	diags.Append(d...)
	missing, d := sortedStringList(ctx, status.Missing)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(mcpConnectorStatusAttrTypes()), diags
	}

	obj, d := types.ObjectValueFrom(ctx, mcpConnectorStatusAttrTypes(), McpConnectorStatusModel{
		KnownStatus:   types.BoolValue(status.KnownStatus),
		Configured:    configured,
		Missing:       missing,
		SetupRequired: types.BoolValue(status.SetupRequired),
	})
	diags.Append(d...)
	return obj, diags
}

func fromAPIModel(ctx context.Context, inst *client.PluginInstallation, prior PluginInstallationResourceModel) (PluginInstallationResourceModel, diag.Diagnostics) {
	importedSkills, diags := importedSkillsFromAPI(ctx, inst.Spec.ImportedSkills)

	marketplaceVal := types.StringNull()
	if inst.Spec.MarketplaceName != nil && *inst.Spec.MarketplaceName != "" {
		marketplaceVal = tfconv.PreserveCaseName(*inst.Spec.MarketplaceName, prior.MarketplaceName)
	}

	pluginVal := types.StringNull()
	if inst.Spec.PluginName != "" {
		pluginVal = tfconv.PreserveCaseName(inst.Spec.PluginName, prior.PluginName)
	}

	sourceType := types.StringNull()
	sourceRepo := types.StringNull()
	sourceURL := types.StringNull()
	if inst.Spec.Source != nil {
		sourceType = tfconv.NormalizeStringValue(inst.Spec.Source.Type)
		sourceRepo = tfconv.NormalizeOptionalString(inst.Spec.Source.Repo)
		sourceURL = tfconv.NormalizeOptionalString(inst.Spec.Source.URL)
	}

	return PluginInstallationResourceModel{
		Name:            tfconv.PreserveCaseName(inst.Metadata.Name, prior.Name),
		MarketplaceName: marketplaceVal,
		PluginName:      pluginVal,
		AutoUpdate:      types.BoolValue(inst.Spec.AutoUpdate),
		Description:     tfconv.NormalizeOptionalString(inst.Spec.Description),
		Version:         tfconv.NormalizeOptionalString(inst.Spec.Version),
		SourceType:      sourceType,
		SourceRepo:      sourceRepo,
		SourceURL:       sourceURL,
		SourceCommit:    tfconv.NormalizeOptionalString(inst.Spec.SourceCommit),
		ImportedSkills:  importedSkills,
	}, diags
}

func mapToDataSourceModel(ctx context.Context, inst *client.PluginInstallation) (PluginInstallationDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	base, d := fromAPIModel(ctx, inst, PluginInstallationResourceModel{})
	diags.Append(d...)

	mcpStatus, d := mcpConnectorStatusFromAPI(ctx, inst.McpConnectorStatus)
	diags.Append(d...)

	return PluginInstallationDataSourceModel{
		Name:               base.Name,
		MarketplaceName:    base.MarketplaceName,
		PluginName:         base.PluginName,
		AutoUpdate:         base.AutoUpdate,
		Description:        base.Description,
		Version:            base.Version,
		SourceType:         base.SourceType,
		SourceRepo:         base.SourceRepo,
		SourceURL:          base.SourceURL,
		SourceCommit:       base.SourceCommit,
		ImportedSkills:     base.ImportedSkills,
		LastAutoUpdateAt:   tfconv.NormalizeOptionalString(inst.Spec.LastAutoUpdateAt),
		AutoUpdateError:    tfconv.NormalizeOptionalString(inst.Spec.AutoUpdateError),
		AutoUpdateRef:      tfconv.NormalizeOptionalString(inst.Spec.AutoUpdateRef),
		McpConnectorStatus: mcpStatus,
	}, diags
}
