// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package provider_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	tfprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("unable to determine caller path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func assertFileExists(t *testing.T, root string, parts ...string) {
	t.Helper()
	full := filepath.Join(append([]string{root}, parts...)...)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		t.Errorf("expected file %s to exist", filepath.Join(parts...))
	}
}

func checkResourceAttributes(t *testing.T, owner string, attrs map[string]rschema.Attribute) {
	t.Helper()
	for name, attr := range attrs {
		full := owner + "." + name
		if strings.TrimSpace(attr.GetMarkdownDescription()) == "" {
			t.Errorf("attribute %s has empty MarkdownDescription", full)
		}
		switch a := attr.(type) {
		case rschema.SingleNestedAttribute:
			checkResourceAttributes(t, full, a.Attributes)
		case rschema.ListNestedAttribute:
			checkResourceAttributes(t, full+"[]", a.NestedObject.Attributes)
		case rschema.SetNestedAttribute:
			checkResourceAttributes(t, full+"[]", a.NestedObject.Attributes)
		case rschema.MapNestedAttribute:
			checkResourceAttributes(t, full+"{}", a.NestedObject.Attributes)
		}
	}
}

func checkResourceBlocks(t *testing.T, owner string, blocks map[string]rschema.Block) {
	t.Helper()
	for name, blk := range blocks {
		full := owner + "." + name
		if strings.TrimSpace(blk.GetMarkdownDescription()) == "" {
			t.Errorf("block %s has empty MarkdownDescription", full)
		}
		switch b := blk.(type) {
		case rschema.SingleNestedBlock:
			checkResourceAttributes(t, full, b.Attributes)
			checkResourceBlocks(t, full, b.Blocks)
		case rschema.ListNestedBlock:
			checkResourceAttributes(t, full+"[]", b.NestedObject.Attributes)
			checkResourceBlocks(t, full+"[]", b.NestedObject.Blocks)
		case rschema.SetNestedBlock:
			checkResourceAttributes(t, full+"[]", b.NestedObject.Attributes)
			checkResourceBlocks(t, full+"[]", b.NestedObject.Blocks)
		}
	}
}

func checkDataSourceAttributes(t *testing.T, owner string, attrs map[string]dschema.Attribute) {
	t.Helper()
	for name, attr := range attrs {
		full := owner + "." + name
		if strings.TrimSpace(attr.GetMarkdownDescription()) == "" {
			t.Errorf("attribute %s has empty MarkdownDescription", full)
		}
		if strings.HasSuffix(name, "_wo") || strings.HasSuffix(name, "_wo_version") {
			t.Errorf("data source attribute %s must not expose write-only or write-only version fields", full)
		}
		if woAttr, ok := attr.(interface{ IsWriteOnly() bool }); ok && woAttr.IsWriteOnly() {
			t.Errorf("data source attribute %s must not be WriteOnly", full)
		}
		switch a := attr.(type) {
		case dschema.SingleNestedAttribute:
			checkDataSourceAttributes(t, full, a.Attributes)
		case dschema.ListNestedAttribute:
			checkDataSourceAttributes(t, full+"[]", a.NestedObject.Attributes)
		case dschema.SetNestedAttribute:
			checkDataSourceAttributes(t, full+"[]", a.NestedObject.Attributes)
		case dschema.MapNestedAttribute:
			checkDataSourceAttributes(t, full+"{}", a.NestedObject.Attributes)
		}
	}
}

// writeOnlyOmittedFromDataSources lists nested secret-bearing resource attributes that the
// server intentionally omits from GET responses for security and therefore cannot appear on
// read-only data sources.
var writeOnlyOmittedFromDataSources = map[string]bool{
	"sreagent_repository.feed_credentials": true,
}

func isWriteOnlyResourceAttribute(typeName, attrName string, attr rschema.Attribute) bool {
	if attr.IsWriteOnly() {
		return true
	}
	if strings.HasSuffix(attrName, "_wo") || strings.HasSuffix(attrName, "_wo_version") {
		return true
	}
	return writeOnlyOmittedFromDataSources[typeName+"."+attrName]
}

func checkDataSourceBlocks(t *testing.T, owner string, blocks map[string]dschema.Block) {
	t.Helper()
	for name, blk := range blocks {
		full := owner + "." + name
		if strings.TrimSpace(blk.GetMarkdownDescription()) == "" {
			t.Errorf("block %s has empty MarkdownDescription", full)
		}
		switch b := blk.(type) {
		case dschema.SingleNestedBlock:
			checkDataSourceAttributes(t, full, b.Attributes)
			checkDataSourceBlocks(t, full, b.Blocks)
		case dschema.ListNestedBlock:
			checkDataSourceAttributes(t, full+"[]", b.NestedObject.Attributes)
			checkDataSourceBlocks(t, full+"[]", b.NestedObject.Blocks)
		case dschema.SetNestedBlock:
			checkDataSourceAttributes(t, full+"[]", b.NestedObject.Attributes)
			checkDataSourceBlocks(t, full+"[]", b.NestedObject.Blocks)
		}
	}
}

// singletonResources explicitly allowlists singleton resources that have no `name` key
// or plural list data source, while still enforcing descriptions, Configure, ModifyPlan,
// singleton ImportState ("default"), singular data-source parity, and docs/spec/examples.
var singletonResources = map[string]bool{
	"sreagent_agent_settings": true,
}

type serverGeneratedNameSpec struct {
	identityAttrs []string
	validIdentity string
	validImportID string
}

// serverGeneratedNameResources explicitly allowlists named resources whose `name`
// attribute is Computed (server-generated) from required identity attributes rather than
// provided directly by the user. Conformance still verifies Computed `name`,
// Required+RequiresReplace+validation on every identity attribute, Configure,
// ModifyPlan, ImportState, singular/plural data-source parity, and docs/spec/examples.
var serverGeneratedNameResources = map[string]serverGeneratedNameSpec{
	"sreagent_plugin_installation": {
		identityAttrs: []string{"marketplace_name", "plugin_name"},
		validIdentity: "ok-name",
		validImportID: "ok-name",
	},
	"sreagent_a2a_incoming_connection": {
		identityAttrs: []string{"tenant_id", "object_id"},
		validIdentity: "11111111-1111-1111-1111-111111111111",
		validImportID: "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222",
	},
}

func checkRequiredIdentityAttribute(t *testing.T, ctx context.Context, typeName, attrName, validSample string, schema rschema.Schema) {
	t.Helper()
	rawAttr, hasAttr := schema.Attributes[attrName]
	if !hasAttr {
		t.Errorf("resource %s missing required `%s` attribute", typeName, attrName)
		return
	}
	strAttr, ok := rawAttr.(rschema.StringAttribute)
	if !ok {
		t.Errorf("resource %s `%s` attribute is %T, want StringAttribute", typeName, attrName, rawAttr)
		return
	}
	if !strAttr.IsRequired() {
		t.Errorf("resource %s `%s` attribute must be Required", typeName, attrName)
	}

	hasRequiresReplace := false
	schemaType := schema.Type().TerraformType(ctx)
	nonNullRaw := nonNullObjectValue(schemaType)
	for _, pm := range strAttr.PlanModifiers {
		var pmResp planmodifier.StringResponse
		pm.PlanModifyString(ctx, planmodifier.StringRequest{
			Path:        path.Root(attrName),
			State:       tfsdk.State{Schema: schema, Raw: nonNullRaw},
			Plan:        tfsdk.Plan{Schema: schema, Raw: nonNullRaw},
			StateValue:  types.StringValue("old-name"),
			PlanValue:   types.StringValue("new-name"),
			ConfigValue: types.StringValue("new-name"),
		}, &pmResp)
		if pmResp.RequiresReplace {
			hasRequiresReplace = true
			break
		}
	}
	if !hasRequiresReplace {
		t.Errorf("resource %s `%s` attribute must have RequiresReplace plan modifier", typeName, attrName)
	}

	// Verify validators reject bad names and accept a valid sample.
	for _, bad := range []string{"", "../x", "a/b"} {
		hasErr := false
		for _, v := range strAttr.Validators {
			var vResp validator.StringResponse
			v.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrName),
				ConfigValue: types.StringValue(bad),
			}, &vResp)
			if vResp.Diagnostics.HasError() {
				hasErr = true
				break
			}
		}
		if !hasErr {
			t.Errorf("resource %s `%s` validators did not reject %q", typeName, attrName, bad)
		}
	}
	for _, v := range strAttr.Validators {
		var vResp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root(attrName),
			ConfigValue: types.StringValue(validSample),
		}, &vResp)
		if vResp.Diagnostics.HasError() {
			t.Errorf("resource %s `%s` validator rejected valid value %q: %v", typeName, attrName, validSample, vResp.Diagnostics)
		}
	}
}

func TestConformance_AllRegisteredResourcesAndDataSources(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := repoRoot(t)
	p := provider.New("conformance")()

	var pMeta tfprovider.MetadataResponse
	p.Metadata(ctx, tfprovider.MetadataRequest{}, &pMeta)
	if pMeta.TypeName != providerconfig.ProviderName {
		t.Fatalf("provider TypeName = %q, want %q", pMeta.TypeName, providerconfig.ProviderName)
	}

	var pSchema tfprovider.SchemaResponse
	p.Schema(ctx, tfprovider.SchemaRequest{}, &pSchema)
	if strings.TrimSpace(pSchema.Schema.MarkdownDescription) == "" {
		t.Error("provider schema has empty MarkdownDescription")
	}
	for attrName, attr := range pSchema.Schema.Attributes {
		if strings.TrimSpace(attr.GetMarkdownDescription()) == "" {
			t.Errorf("provider attribute %q has empty MarkdownDescription", attrName)
		}
	}

	// Build map of all registered data sources and their schemas.
	dsSchemas := make(map[string]dschema.Schema)
	for _, ctor := range p.DataSources(ctx) {
		ds := ctor()
		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		typeName := meta.TypeName
		shortName := strings.TrimPrefix(typeName, pMeta.TypeName+"_")

		var sResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)
		if sResp.Diagnostics.HasError() {
			t.Errorf("data source %s Schema() returned errors: %v", typeName, sResp.Diagnostics)
			continue
		}
		if strings.TrimSpace(sResp.Schema.MarkdownDescription) == "" {
			t.Errorf("data source %s has empty MarkdownDescription", typeName)
		}
		checkDataSourceAttributes(t, "data."+typeName, sResp.Schema.Attributes)
		checkDataSourceBlocks(t, "data."+typeName, sResp.Schema.Blocks)
		dsSchemas[typeName] = sResp.Schema

		// Configure with wrong ProviderData type must return an error diagnostic.
		if configurable, ok := ds.(datasource.DataSourceWithConfigure); ok {
			var cfgResp datasource.ConfigureResponse
			configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: "wrong-type"}, &cfgResp)
			if !cfgResp.Diagnostics.HasError() {
				t.Errorf("data source %s Configure() with wrong ProviderData type expected error", typeName)
			}
		} else {
			t.Errorf("data source %s does not implement DataSourceWithConfigure", typeName)
		}

		assertFileExists(t, root, "examples", "data-sources", typeName, "data-source.tf")
		assertFileExists(t, root, "docs", "data-sources", shortName+".md")
	}

	registeredResources := make(map[string]struct{})
	for _, ctor := range p.Resources(ctx) {
		res := ctor()
		var meta resource.MetadataResponse
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		typeName := meta.TypeName
		shortName := strings.TrimPrefix(typeName, pMeta.TypeName+"_")
		registeredResources[shortName] = struct{}{}

		var sResp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &sResp)
		if sResp.Diagnostics.HasError() {
			t.Errorf("resource %s Schema() returned errors: %v", typeName, sResp.Diagnostics)
			continue
		}
		if strings.TrimSpace(sResp.Schema.MarkdownDescription) == "" {
			t.Errorf("resource %s has empty MarkdownDescription", typeName)
		}
		checkResourceAttributes(t, typeName, sResp.Schema.Attributes)
		checkResourceBlocks(t, typeName, sResp.Schema.Blocks)

		isSingleton := singletonResources[typeName]
		genSpec, isServerGeneratedName := serverGeneratedNameResources[typeName]

		switch {
		case isSingleton:
			rawIDAttr, hasID := sResp.Schema.Attributes["id"]
			if !hasID {
				t.Errorf("singleton resource %s missing computed `id` attribute", typeName)
			} else if idAttr, ok := rawIDAttr.(rschema.StringAttribute); !ok || !idAttr.IsComputed() {
				t.Errorf("singleton resource %s `id` attribute must be a Computed StringAttribute", typeName)
			}
		case isServerGeneratedName:
			rawNameAttr, hasName := sResp.Schema.Attributes["name"]
			if !hasName {
				t.Errorf("resource %s missing computed `name` attribute", typeName)
			} else if nameAttr, ok := rawNameAttr.(rschema.StringAttribute); !ok || !nameAttr.IsComputed() {
				t.Errorf("resource %s `name` attribute must be a Computed StringAttribute", typeName)
			}
			for _, idAttr := range genSpec.identityAttrs {
				checkRequiredIdentityAttribute(t, ctx, typeName, idAttr, genSpec.validIdentity, sResp.Schema)
			}
		default:
			checkRequiredIdentityAttribute(t, ctx, typeName, "name", "ok-name", sResp.Schema)
		}

		// Verify ResourceWithConfigure rejects wrong ProviderData type.
		if configurable, ok := res.(resource.ResourceWithConfigure); ok {
			var cfgResp resource.ConfigureResponse
			configurable.Configure(ctx, resource.ConfigureRequest{ProviderData: "wrong-type"}, &cfgResp)
			if !cfgResp.Diagnostics.HasError() {
				t.Errorf("resource %s Configure() with wrong ProviderData type expected error", typeName)
			}
		} else {
			t.Errorf("resource %s does not implement ResourceWithConfigure", typeName)
		}

		// Verify ResourceWithModifyPlan is implemented (for external ownership protection).
		if _, ok := res.(resource.ResourceWithModifyPlan); !ok {
			t.Errorf("resource %s does not implement ResourceWithModifyPlan", typeName)
		}

		// Verify ResourceWithImportState rejects invalid IDs and accepts valid IDs.
		importer, ok := res.(resource.ResourceWithImportState)
		switch {
		case !ok:
			t.Errorf("resource %s does not implement ResourceWithImportState", typeName)
		case isSingleton:
			for _, badID := range []string{"", "../x", "a/b", "other"} {
				var impResp resource.ImportStateResponse
				importer.ImportState(ctx, resource.ImportStateRequest{ID: badID}, &impResp)
				if !impResp.Diagnostics.HasError() {
					t.Errorf("singleton resource %s ImportState(%q) expected error, got none", typeName, badID)
				}
			}
			schemaType := sResp.Schema.Type().TerraformType(ctx)
			okResp := resource.ImportStateResponse{
				State: tfsdk.State{
					Schema: sResp.Schema,
					Raw:    tftypes.NewValue(schemaType, nil),
				},
			}
			importer.ImportState(ctx, resource.ImportStateRequest{ID: "default"}, &okResp)
			if okResp.Diagnostics.HasError() {
				t.Errorf("singleton resource %s ImportState(%q) unexpected error: %v", typeName, "default", okResp.Diagnostics)
			}
			var importedID types.String
			if diags := okResp.State.GetAttribute(ctx, path.Root("id"), &importedID); diags.HasError() || importedID.ValueString() != "default" {
				t.Errorf("singleton resource %s ImportState(%q) state.id = %v (diags: %v), want default", typeName, "default", importedID, diags)
			}
		default:
			validImportID := "ok-name"
			if isServerGeneratedName && genSpec.validImportID != "" {
				validImportID = genSpec.validImportID
			}
			for _, badID := range []string{"", "../x", "a/b"} {
				var impResp resource.ImportStateResponse
				importer.ImportState(ctx, resource.ImportStateRequest{ID: badID}, &impResp)
				if !impResp.Diagnostics.HasError() {
					t.Errorf("resource %s ImportState(%q) expected error, got none", typeName, badID)
				}
			}
			schemaType := sResp.Schema.Type().TerraformType(ctx)
			okResp := resource.ImportStateResponse{
				State: tfsdk.State{
					Schema: sResp.Schema,
					Raw:    tftypes.NewValue(schemaType, nil),
				},
			}
			importer.ImportState(ctx, resource.ImportStateRequest{ID: validImportID}, &okResp)
			if okResp.Diagnostics.HasError() {
				t.Errorf("resource %s ImportState(%q) unexpected error: %v", typeName, validImportID, okResp.Diagnostics)
			}
			var importedName types.String
			if diags := okResp.State.GetAttribute(ctx, path.Root("name"), &importedName); diags.HasError() || importedName.ValueString() != validImportID {
				t.Errorf("resource %s ImportState(%q) state.name = %v (diags: %v), want %s", typeName, validImportID, importedName, diags, validImportID)
			}
		}

		// Verify matching singular data source covers every non-write-only resource attribute
		// and never exposes write-only attributes.
		singularSchema, hasSingular := dsSchemas[typeName]
		if !hasSingular {
			t.Errorf("resource %s is missing singular data source data.%s", typeName, typeName)
		} else {
			for attrName, attr := range sResp.Schema.Attributes {
				if isWriteOnlyResourceAttribute(typeName, attrName, attr) {
					if _, leaked := singularSchema.Attributes[attrName]; leaked {
						t.Errorf("data.%s must not expose write-only attribute %q", typeName, attrName)
					}
					continue
				}
				if _, ok := singularSchema.Attributes[attrName]; !ok {
					t.Errorf("data.%s missing resource attribute %q", typeName, attrName)
				}
			}
		}

		// Non-singleton resources must also provide a plural list data source.
		if !isSingleton {
			pluralShort := pluralizeResourceName(shortName)
			pluralType := pMeta.TypeName + "_" + pluralShort
			pluralListAttr := pluralShort
			pluralSchema, hasPlural := dsSchemas[pluralType]
			if !hasPlural {
				t.Errorf("resource %s is missing plural data source data.%s", typeName, pluralType)
			} else {
				rawListAttr, ok := pluralSchema.Attributes[pluralListAttr]
				if !ok {
					t.Errorf("data.%s missing list attribute %q", pluralType, pluralListAttr)
				} else if listNested, ok := rawListAttr.(dschema.ListNestedAttribute); !ok {
					t.Errorf("data.%s.%s is %T, want ListNestedAttribute", pluralType, pluralListAttr, rawListAttr)
				} else {
					for attrName, attr := range sResp.Schema.Attributes {
						if isWriteOnlyResourceAttribute(typeName, attrName, attr) {
							if _, leaked := listNested.NestedObject.Attributes[attrName]; leaked {
								t.Errorf("data.%s.%s[] must not expose write-only attribute %q", pluralType, pluralListAttr, attrName)
							}
							continue
						}
						if _, ok := listNested.NestedObject.Attributes[attrName]; !ok {
							t.Errorf("data.%s.%s[] missing resource attribute %q", pluralType, pluralListAttr, attrName)
						}
					}
				}
			}
		}

		// Verify spec, examples, and generated docs exist for every resource.
		assertFileExists(t, root, "spec", "resources", shortName+".md")
		assertFileExists(t, root, "examples", "resources", typeName, "resource.tf")
		assertFileExists(t, root, "examples", "resources", typeName, "import.sh")
		assertFileExists(t, root, "docs", "resources", shortName+".md")
	}

	// Verify internal/services/* directories match registered resources 1:1.
	entries, err := os.ReadDir(filepath.Join(root, "internal", "services"))
	if err != nil {
		t.Fatalf("reading internal/services: %v", err)
	}
	var serviceDirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			serviceDirs = append(serviceDirs, entry.Name())
		}
	}
	var registeredList []string
	for name := range registeredResources {
		registeredList = append(registeredList, name)
	}
	sort.Strings(serviceDirs)
	sort.Strings(registeredList)
	if strings.Join(serviceDirs, ",") != strings.Join(registeredList, ",") {
		t.Errorf("internal/services directories %v do not match registered resources %v", serviceDirs, registeredList)
	}
}

func pluralizeResourceName(name string) string {
	if name == "" {
		return name
	}
	parts := strings.Split(name, "_")
	last := parts[len(parts)-1]
	if len(last) >= 2 && strings.HasSuffix(last, "y") {
		switch last[len(last)-2] {
		case 'a', 'e', 'i', 'o', 'u':
			last += "s"
		default:
			last = last[:len(last)-1] + "ies"
		}
	} else {
		matched := false
		for _, suffix := range []string{"s", "x", "z", "ch", "sh"} {
			if strings.HasSuffix(last, suffix) {
				last += "es"
				matched = true
				break
			}
		}
		if !matched {
			last += "s"
		}
	}
	parts[len(parts)-1] = last
	return strings.Join(parts, "_")
}

func nonNullObjectValue(t tftypes.Type) tftypes.Value {
	objType, ok := t.(tftypes.Object)
	if !ok {
		return tftypes.NewValue(t, tftypes.UnknownValue)
	}
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for k, attrType := range objType.AttributeTypes {
		vals[k] = tftypes.NewValue(attrType, nil)
	}
	return tftypes.NewValue(objType, vals)
}

// noOwnershipReadAllowlist lists service packages whose wire payloads cannot carry
// server ownership markers (and therefore do not call HandleExternalOwnershipRead).
// Every other service package must wire the full ownership triplet.
var noOwnershipReadAllowlist = map[string]string{
	"a2a_outgoing_connection": "server enforces strict JSON schema without ownership fields",
	"plugin_installation":     "installation manifest route does not expose ownership markers",
}

// TestConformance_ServiceInvariants statically verifies provider invariants across
// every registered service package so regressions fail go test automatically.
func TestConformance_ServiceInvariants(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := provider.New("test")()
	root := repoRoot(t)

	var pMeta tfprovider.MetadataResponse
	p.Metadata(ctx, tfprovider.MetadataRequest{}, &pMeta)

	previewResources := make(map[string]bool)
	for _, rf := range p.Resources(ctx) {
		res := rf()
		var meta resource.MetadataResponse
		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		var sResp resource.SchemaResponse
		res.Schema(ctx, resource.SchemaRequest{}, &sResp)

		shortName := strings.TrimPrefix(meta.TypeName, pMeta.TypeName+"_")
		isPreview := strings.Contains(sResp.Schema.MarkdownDescription, "**Preview:**")
		previewResources[shortName] = isPreview

		resPath := filepath.Join(root, "internal", "services", shortName, "resource.go")
		calls := collectProviderDataCalls(t, resPath)

		if !calls["CheckExternalOwnershipModifyPlan"] {
			t.Errorf("service %s/resource.go must call providerdata.CheckExternalOwnershipModifyPlan", shortName)
		}
		if !calls["SkipDeleteIfExternallyOwned"] {
			t.Errorf("service %s/resource.go must call providerdata.SkipDeleteIfExternallyOwned", shortName)
		}
		if _, allowlisted := noOwnershipReadAllowlist[shortName]; !allowlisted && !calls["HandleExternalOwnershipRead"] {
			t.Errorf("service %s/resource.go must call providerdata.HandleExternalOwnershipRead (or document why in noOwnershipReadAllowlist)", shortName)
		}
		if isPreview && !calls["RequirePreview"] {
			t.Errorf("preview resource %s has a Preview doc notice but %s/resource.go does not call providerdata.RequirePreview", meta.TypeName, shortName)
		}
		if !isPreview && calls["RequirePreview"] {
			t.Errorf("resource %s calls providerdata.RequirePreview but its schema MarkdownDescription is missing a '**Preview:**' notice", meta.TypeName)
		}
	}

	for _, df := range p.DataSources(ctx) {
		ds := df()
		var meta datasource.MetadataResponse
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: pMeta.TypeName}, &meta)
		var sResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &sResp)

		shortName := strings.TrimPrefix(meta.TypeName, pMeta.TypeName+"_")
		isPreview := strings.Contains(sResp.Schema.MarkdownDescription, "**Preview:**")

		// Locate matching service directory for singular or plural data source.
		serviceDir := shortName
		if _, exists := previewResources[serviceDir]; !exists {
			for svc := range previewResources {
				if pluralizeResourceName(svc) == shortName {
					serviceDir = svc
					break
				}
			}
		}
		dsFile := "data_source.go"
		if serviceDir != shortName {
			dsFile = "list_data_source.go"
		}
		dsPath := filepath.Join(root, "internal", "services", serviceDir, dsFile)
		calls := collectProviderDataCalls(t, dsPath)

		if isPreview && !calls["RequirePreviewDataSource"] {
			t.Errorf("preview data source data.%s has a Preview doc notice but %s/%s does not call providerdata.RequirePreviewDataSource", meta.TypeName, serviceDir, dsFile)
		}
		if !isPreview && calls["RequirePreviewDataSource"] {
			t.Errorf("data source data.%s calls providerdata.RequirePreviewDataSource but its schema MarkdownDescription is missing a '**Preview:**' notice", meta.TypeName)
		}
	}
}

func collectProviderDataCalls(t *testing.T, goFile string) map[string]bool {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, goFile, nil, 0)
	if err != nil {
		t.Fatalf("parsing %s: %v", goFile, err)
	}

	calls := make(map[string]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkgIdent, ok := sel.X.(*ast.Ident)
		if ok && pkgIdent.Name == "providerdata" {
			calls[sel.Sel.Name] = true
		}
		return true
	})
	return calls
}
