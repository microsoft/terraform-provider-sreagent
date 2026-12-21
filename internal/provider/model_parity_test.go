// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package provider_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	tfprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/a2a_incoming_connection"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/a2a_outgoing_connection"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/agent_settings"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/azure_devops_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/client_config"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/common_prompt"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/hook"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/http_trigger"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/knowledge_file"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/kusto_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/link_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/plugin_installation"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/plugin_marketplace"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/python_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/repository"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/response_plan"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/scheduled_task"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/skill"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/subagent"
)

// modelSpec maps one schema to its Go model. nested maps a nested object
// attribute path (dot separated, list, set, and map elements included) to the
// struct that ObjectAs, ElementsAs, or ValueFrom decode it into when the model
// field itself is a types.Object, types.List, types.Set, or types.Map.
type modelSpec struct {
	model  any
	nested map[string]any
}

type serviceModels struct {
	resource   *modelSpec
	dataSource *modelSpec
}

// modelSpecs lists the model of every registered resource and data source.
// TestConformance_ModelSchemaParity fails when a registered type or an
// exported *Model struct in internal/services is missing here.
var modelSpecs = map[string]serviceModels{
	"sreagent_a2a_incoming_connection": {
		resource:   &modelSpec{a2a_incoming_connection.A2AIncomingConnectionResourceModel{}, map[string]any{"managed_identity_reference": a2a_incoming_connection.ManagedIdentityReferenceModel{}}},
		dataSource: &modelSpec{a2a_incoming_connection.A2AIncomingConnectionDataSourceModel{}, map[string]any{"managed_identity_reference": a2a_incoming_connection.ManagedIdentityReferenceModel{}}},
	},
	"sreagent_a2a_outgoing_connection": {
		resource:   &modelSpec{a2a_outgoing_connection.A2AOutgoingConnectionResourceModel{}, map[string]any{"managed_identity": a2a_outgoing_connection.ManagedIdentitySelectorModel{}}},
		dataSource: &modelSpec{a2a_outgoing_connection.A2AOutgoingConnectionDataSourceModel{}, map[string]any{"managed_identity": a2a_outgoing_connection.ManagedIdentitySelectorModel{}}},
	},
	"sreagent_agent_settings": {
		resource: &modelSpec{agent_settings.AgentSettingsResourceModel{}, map[string]any{
			"tool_permissions":    agent_settings.ToolPermissionsModel{},
			"approval_expiration": agent_settings.ApprovalExpirationModel{},
		}},
		dataSource: &modelSpec{agent_settings.AgentSettingsDataSourceModel{}, map[string]any{
			"tool_permissions":    agent_settings.ToolPermissionsModel{},
			"approval_expiration": agent_settings.ApprovalExpirationModel{},
		}},
	},
	"sreagent_azure_devops_auth": {
		resource:   &modelSpec{azure_devops_auth.AzureDevOpsAuthResourceModel{}, nil},
		dataSource: &modelSpec{azure_devops_auth.AzureDevOpsAuthDataSourceModel{}, nil},
	},
	"sreagent_client_config": {
		dataSource: &modelSpec{client_config.ClientConfigDataSourceModel{}, nil},
	},
	"sreagent_common_prompt": {
		resource:   &modelSpec{common_prompt.CommonPromptResourceModel{}, nil},
		dataSource: &modelSpec{common_prompt.CommonPromptDataSourceModel{}, nil},
	},
	"sreagent_github_auth": {
		resource:   &modelSpec{github_auth.GitHubAuthResourceModel{}, map[string]any{"scope": github_auth.GitHubAuthScopeModel{}}},
		dataSource: &modelSpec{github_auth.GitHubAuthDataSourceModel{}, map[string]any{"scope": github_auth.GitHubAuthScopeModel{}}},
	},
	"sreagent_hook": {
		resource:   &modelSpec{hook.HookResourceModel{}, nil},
		dataSource: &modelSpec{hook.HookDataSourceModel{}, nil},
	},
	"sreagent_http_trigger": {
		resource:   &modelSpec{http_trigger.HTTPTriggerResourceModel{}, nil},
		dataSource: &modelSpec{http_trigger.HTTPTriggerDataSourceModel{}, nil},
	},
	"sreagent_knowledge_file": {
		resource:   &modelSpec{knowledge_file.KnowledgeFileResourceModel{}, nil},
		dataSource: &modelSpec{knowledge_file.KnowledgeFileDataSourceModel{}, nil},
	},
	"sreagent_kusto_tool": {
		resource:   &modelSpec{kusto_tool.KustoToolResourceModel{}, map[string]any{"parameters": kusto_tool.KustoToolParameterModel{}}},
		dataSource: &modelSpec{kusto_tool.KustoToolDataSourceModel{}, map[string]any{"parameters": kusto_tool.KustoToolParameterModel{}}},
	},
	"sreagent_link_tool": {
		resource:   &modelSpec{link_tool.LinkToolResourceModel{}, map[string]any{"parameters": link_tool.LinkToolParameterModel{}}},
		dataSource: &modelSpec{link_tool.LinkToolDataSourceModel{}, map[string]any{"parameters": link_tool.LinkToolParameterModel{}}},
	},
	"sreagent_plugin_installation": {
		resource: &modelSpec{plugin_installation.PluginInstallationResourceModel{}, map[string]any{"imported_skills": plugin_installation.ImportedSkillModel{}}},
		dataSource: &modelSpec{plugin_installation.PluginInstallationDataSourceModel{}, map[string]any{
			"imported_skills":      plugin_installation.ImportedSkillModel{},
			"mcp_connector_status": plugin_installation.McpConnectorStatusModel{},
		}},
	},
	"sreagent_plugin_marketplace": {
		resource: &modelSpec{plugin_marketplace.PluginMarketplaceResourceModel{}, map[string]any{
			"owner":       plugin_marketplace.PluginMarketplaceOwnerModel{},
			"credentials": plugin_marketplace.PluginMarketplaceCredentialsModel{},
		}},
		dataSource: &modelSpec{plugin_marketplace.PluginMarketplaceDataSourceModel{}, map[string]any{
			"owner":       plugin_marketplace.PluginMarketplaceOwnerModel{},
			"credentials": plugin_marketplace.PluginMarketplaceCredentialsDataSourceModel{},
		}},
	},
	"sreagent_python_tool": {
		resource:   &modelSpec{python_tool.PythonToolResourceModel{}, map[string]any{"parameters": python_tool.PythonToolParameterModel{}}},
		dataSource: &modelSpec{python_tool.PythonToolDataSourceModel{}, map[string]any{"parameters": python_tool.PythonToolParameterModel{}}},
	},
	"sreagent_repository": {
		resource:   &modelSpec{repository.RepositoryResourceModel{}, map[string]any{"feed_credentials": repository.RepositoryFeedCredentialModel{}}},
		dataSource: &modelSpec{repository.RepositoryDataSourceModel{}, nil},
	},
	"sreagent_response_plan": {
		resource:   &modelSpec{response_plan.ResponsePlanResourceModel{}, nil},
		dataSource: &modelSpec{response_plan.ResponsePlanDataSourceModel{}, nil},
	},
	"sreagent_scheduled_task": {
		resource:   &modelSpec{scheduled_task.ScheduledTaskResourceModel{}, nil},
		dataSource: &modelSpec{scheduled_task.ScheduledTaskDataSourceModel{}, nil},
	},
	"sreagent_skill": {
		resource:   &modelSpec{skill.SkillResourceModel{}, nil},
		dataSource: &modelSpec{skill.SkillDataSourceModel{}, nil},
	},
	"sreagent_subagent": {
		resource:   &modelSpec{subagent.SubagentResourceModel{}, subagentHooksModels},
		dataSource: &modelSpec{subagent.SubagentDataSourceModel{}, subagentHooksModels},
	},
}

var subagentHooksModels = map[string]any{
	"hooks":               subagent.SubagentHooksModel{},
	"hooks.start":         subagent.SubagentHookEntryModel{},
	"hooks.pre_tool_use":  subagent.SubagentHookEntryModel{},
	"hooks.post_tool_use": subagent.SubagentHookEntryModel{},
	"hooks.stop":          subagent.SubagentHookEntryModel{},
}

var attrValueType = reflect.TypeFor[attr.Value]()

// objectAttrTypes returns the attribute types of t when t is an object, or a
// list, set, or map of objects.
func objectAttrTypes(t attr.Type) map[string]attr.Type {
	for {
		switch v := t.(type) {
		case attr.TypeWithAttributeTypes:
			return v.AttributeTypes()
		case attr.TypeWithElementType:
			t = v.ElementType()
		default:
			return nil
		}
	}
}

// structElem returns the struct type behind t (through pointers, slices, and
// maps) when t is a plain Go struct rather than a framework attr.Value.
func structElem(t reflect.Type) reflect.Type {
	for {
		if t.Implements(attrValueType) || reflect.PointerTo(t).Implements(attrValueType) {
			return nil
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			t = t.Elem()
		case reflect.Struct:
			return t
		default:
			return nil
		}
	}
}

// modelSchemaMismatches compares the tfsdk tags of model with the attribute
// names in attrTypes and recurses into nested objects. nested maps nested
// attribute paths to their Go struct; used records the nested paths it visits.
func modelSchemaMismatches(path string, model reflect.Type, attrTypes map[string]attr.Type, nested map[string]reflect.Type, used map[string]bool) []string {
	for model.Kind() == reflect.Pointer {
		model = model.Elem()
	}
	var out []string
	label := func(name string) string {
		if path == "" {
			return name
		}
		return path + "." + name
	}
	tags := map[string]reflect.StructField{}
	for i := range model.NumField() {
		f := model.Field(i)
		if !f.IsExported() {
			continue
		}
		tag, ok := f.Tag.Lookup("tfsdk")
		if !ok {
			out = append(out, model.Name()+"."+f.Name+": exported field has no tfsdk tag")
			continue
		}
		if tag == "-" {
			continue
		}
		tags[tag] = f
	}

	for _, name := range slices.Sorted(maps.Keys(tags)) {
		f := tags[name]
		at, ok := attrTypes[name]
		if !ok {
			out = append(out, label(name)+": "+model.Name()+"."+f.Name+" has no schema attribute")
			continue
		}
		obj := objectAttrTypes(at)
		goStruct := structElem(f.Type)
		switch {
		case obj == nil && goStruct != nil:
			out = append(out, label(name)+": "+model.Name()+"."+f.Name+" is a struct but the schema attribute is not an object")
		case obj == nil:
		case goStruct != nil:
			out = append(out, modelSchemaMismatches(label(name), goStruct, obj, nested, used)...)
		default:
			nt, ok := nested[label(name)]
			if !ok {
				out = append(out, label(name)+": nested object attribute has no registered model")
				continue
			}
			used[label(name)] = true
			out = append(out, modelSchemaMismatches(label(name), nt, obj, nested, used)...)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(attrTypes)) {
		if _, ok := tags[name]; !ok {
			out = append(out, label(name)+": schema attribute has no field in "+model.Name())
		}
	}
	return out
}

// checkModelSpec reports mismatches between spec and a schema type, including
// registered nested paths that the schema does not reach.
func checkModelSpec(spec *modelSpec, schemaType attr.Type) []string {
	nested := map[string]reflect.Type{}
	for p, v := range spec.nested {
		nested[p] = reflect.TypeOf(v)
	}
	used := map[string]bool{}
	out := modelSchemaMismatches("", reflect.TypeOf(spec.model), objectAttrTypes(schemaType), nested, used)
	for p := range nested {
		if !used[p] {
			out = append(out, p+": registered nested model is never used")
		}
	}
	sort.Strings(out)
	return out
}

func TestConformance_ModelSchemaParity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := provider.New("test")()
	var pMeta tfprovider.MetadataResponse
	p.Metadata(ctx, tfprovider.MetadataRequest{}, &pMeta)

	referenced := map[string]bool{}
	reference := func(spec *modelSpec) {
		for _, v := range append([]any{spec.model}, slices.Collect(maps.Values(spec.nested))...) {
			rt := reflect.TypeOf(v)
			referenced[filepath.Base(rt.PkgPath())+"."+rt.Name()] = true
		}
	}

	for _, ctor := range p.Resources(ctx) {
		res := ctor()
		var meta resource.MetadataResponse
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		var sResp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &sResp)
		spec := modelSpecs[meta.TypeName].resource
		if spec == nil {
			t.Errorf("resource %s has no model in modelSpecs", meta.TypeName)
			continue
		}
		reference(spec)
		for _, m := range checkModelSpec(spec, sResp.Schema.Type()) {
			t.Errorf("resource %s: %s", meta.TypeName, m)
		}
	}
	for _, ctor := range p.DataSources(ctx) {
		ds := ctor()
		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		var sResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
		spec := modelSpecs[meta.TypeName].dataSource
		if spec == nil {
			t.Errorf("data source %s has no model in modelSpecs", meta.TypeName)
			continue
		}
		reference(spec)
		for _, m := range checkModelSpec(spec, sResp.Schema.Type()) {
			t.Errorf("data source %s: %s", meta.TypeName, m)
		}
	}

	for _, model := range exportedServiceModels(t, filepath.Join(repoRoot(t), "internal", "services")) {
		if !referenced[model] {
			t.Errorf("model %s is not registered in modelSpecs, so its tfsdk tags are not checked", model)
		}
	}
}

// exportedServiceModels returns "<package>.<Type>" for every exported struct
// whose name ends in Model in non-test files under servicesDir.
func exportedServiceModels(t *testing.T, servicesDir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(servicesDir, "*", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parsing %s: %v", f, err)
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				if _, isStruct := ts.Type.(*ast.StructType); isStruct && ts.Name.IsExported() && strings.HasSuffix(ts.Name.Name, "Model") {
					out = append(out, file.Name.Name+"."+ts.Name.Name)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// Fixtures for TestConformance_ModelSchemaParityDetectsMismatches. Each one
// seeds a specific drift between a model and its schema.
type parityFixtureItem struct {
	Key   types.String `tfsdk:"key"`
	Stale types.String `tfsdk:"stale"`
}

type parityFixtureSettings struct {
	Enabled types.Bool `tfsdk:"enabled"`
}

type parityFixtureModel struct {
	Name     types.String        `tfsdk:"name"`
	Extra    types.String        `tfsdk:"extra"`
	Settings types.Object        `tfsdk:"settings"`
	Items    []parityFixtureItem `tfsdk:"items"`
	Labels   types.Map           `tfsdk:"labels"`
	Ignored  string              `tfsdk:"-"`
}

type parityFixtureGoodItem struct {
	Key   types.String `tfsdk:"key"`
	Value types.String `tfsdk:"value"`
}

func TestConformance_ModelSchemaParityDetectsMismatches(t *testing.T) {
	t.Parallel()

	schema := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"name":        rschema.StringAttribute{Required: true},
		"description": rschema.StringAttribute{Optional: true},
		"settings": rschema.SingleNestedAttribute{Optional: true, Attributes: map[string]rschema.Attribute{
			"enabled": rschema.BoolAttribute{Optional: true},
			"mode":    rschema.StringAttribute{Optional: true},
		}},
		"items": rschema.ListNestedAttribute{Optional: true, NestedObject: rschema.NestedAttributeObject{Attributes: map[string]rschema.Attribute{
			"key":   rschema.StringAttribute{Required: true},
			"value": rschema.StringAttribute{Optional: true},
		}}},
		"labels": rschema.MapAttribute{Optional: true, ElementType: types.StringType},
	}}

	got := checkModelSpec(&modelSpec{
		model:  parityFixtureModel{},
		nested: map[string]any{"settings": parityFixtureSettings{}, "unused": parityFixtureSettings{}},
	}, schema.Type())
	want := []string{
		"description: schema attribute has no field in parityFixtureModel",
		"extra: parityFixtureModel.Extra has no schema attribute",
		"items.stale: parityFixtureItem.Stale has no schema attribute",
		"items.value: schema attribute has no field in parityFixtureItem",
		"settings.mode: schema attribute has no field in parityFixtureSettings",
		"unused: registered nested model is never used",
	}
	if !slices.Equal(got, want) {
		t.Errorf("mismatches:\n  got  %q\n  want %q", got, want)
	}

	if got := checkModelSpec(&modelSpec{model: struct {
		Name  types.String `tfsdk:"name"`
		Items types.List   `tfsdk:"items"`
	}{}}, rschema.Schema{Attributes: map[string]rschema.Attribute{
		"name":  rschema.StringAttribute{Required: true},
		"items": schema.Attributes["items"],
	}}.Type()); !slices.Equal(got, []string{"items: nested object attribute has no registered model"}) {
		t.Errorf("unregistered nested object: got %q", got)
	}

	if got := checkModelSpec(&modelSpec{model: struct {
		Name  types.String            `tfsdk:"name"`
		Items []parityFixtureGoodItem `tfsdk:"items"`
	}{}}, rschema.Schema{Attributes: map[string]rschema.Attribute{
		"name":  rschema.StringAttribute{Required: true},
		"items": schema.Attributes["items"],
	}}.Type()); len(got) != 0 {
		t.Errorf("matching model reported mismatches: %q", got)
	}
}
