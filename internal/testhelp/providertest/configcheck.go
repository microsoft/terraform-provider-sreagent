// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providertest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

// ExpectConfigError runs the plan-time provider RPCs that Terraform calls for
// a new object against the "sreagent" provider from factories, and fails t
// unless an error diagnostic matches want.
//
// cfg holds one provider "sreagent" block and exactly one resource or data
// block, using literal values only. For a resource, the helper calls
// ValidateResourceConfig on an unconfigured provider and, when that passes,
// ConfigureProvider and PlanResourceChange for a create. For a data source, it
// calls ValidateDataResourceConfig. Each error is rendered as its summary, the
// "with" address and attribute path, and its detail, so patterns written for
// Terraform CLI output keep matching. Checks that depend on Terraform core, on
// state, or on Read belong in resource.UnitTest steps instead.
func ExpectConfigError(t testing.TB, factories map[string]func() (tfprotov6.ProviderServer, error), cfg string, want *regexp.Regexp) {
	t.Helper()

	got, err := planConfigDiagnostics(context.Background(), factories, cfg)
	if err != nil {
		t.Fatalf("ExpectConfigError: %v", err)
	}
	if got == "" {
		t.Fatalf("expected an error matching %q, got no error diagnostics", want)
	}
	if !want.MatchString(got) {
		t.Fatalf("expected an error matching %q, got:\n%s", want, got)
	}
}

type configBlock struct {
	kind     string // "resource" or "data"
	typeName string
	address  string
	body     *hclsyntax.Body
}

func planConfigDiagnostics(ctx context.Context, factories map[string]func() (tfprotov6.ProviderServer, error), cfg string) (string, error) {
	file, parseDiags := hclsyntax.ParseConfig([]byte(cfg), "config.tf", hcl.InitialPos)
	if parseDiags.HasErrors() {
		return "", fmt.Errorf("parsing config: %s", parseDiags.Error())
	}
	root, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return "", fmt.Errorf("unexpected HCL body type %T", file.Body)
	}

	var providerBody *hclsyntax.Body
	var target *configBlock
	for _, b := range root.Blocks {
		switch {
		case b.Type == "provider" && len(b.Labels) == 1 && b.Labels[0] == "sreagent":
			providerBody = b.Body
		case (b.Type == "resource" || b.Type == "data") && len(b.Labels) == 2:
			if target != nil {
				return "", fmt.Errorf("config must hold exactly one resource or data block")
			}
			addr := b.Labels[0] + "." + b.Labels[1]
			if b.Type == "data" {
				addr = "data." + addr
			}
			target = &configBlock{kind: b.Type, typeName: b.Labels[0], address: addr, body: b.Body}
		default:
			return "", fmt.Errorf("unsupported top-level block %s %v", b.Type, b.Labels)
		}
	}
	if providerBody == nil || target == nil {
		return "", fmt.Errorf(`config must hold a provider "sreagent" block and one resource or data block`)
	}

	factory, ok := factories["sreagent"]
	if !ok {
		return "", fmt.Errorf(`factories must include "sreagent"`)
	}
	server, err := factory()
	if err != nil {
		return "", fmt.Errorf("creating provider server: %w", err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		return "", fmt.Errorf("GetProviderSchema: %w", err)
	}
	if out := renderErrors("", schemas.Diagnostics); out != "" {
		return "", fmt.Errorf("GetProviderSchema returned errors:\n%s", out)
	}

	providerCfg, _, err := blockDynamicValue(providerBody, schemas.Provider.Block)
	if err != nil {
		return "", fmt.Errorf("provider block: %w", err)
	}

	var diags []*tfprotov6.Diagnostic
	add := func(d []*tfprotov6.Diagnostic) bool {
		diags = append(diags, d...)
		return renderErrors("", d) != ""
	}

	vp, err := server.ValidateProviderConfig(ctx, &tfprotov6.ValidateProviderConfigRequest{Config: providerCfg})
	if err != nil {
		return "", fmt.Errorf("ValidateProviderConfig: %w", err)
	}
	if add(vp.Diagnostics) {
		return renderErrors(target.address, diags), nil
	}

	if target.kind == "data" {
		s, ok := schemas.DataSourceSchemas[target.typeName]
		if !ok {
			return "", fmt.Errorf("unknown data source type %q", target.typeName)
		}
		config, _, err := blockDynamicValue(target.body, s.Block)
		if err != nil {
			return "", fmt.Errorf("%s: %w", target.address, err)
		}
		resp, err := server.ValidateDataResourceConfig(ctx, &tfprotov6.ValidateDataResourceConfigRequest{TypeName: target.typeName, Config: config})
		if err != nil {
			return "", fmt.Errorf("ValidateDataResourceConfig: %w", err)
		}
		add(resp.Diagnostics)
		return renderErrors(target.address, diags), nil
	}

	s, ok := schemas.ResourceSchemas[target.typeName]
	if !ok {
		return "", fmt.Errorf("unknown resource type %q", target.typeName)
	}
	config, proposed, err := blockDynamicValue(target.body, s.Block)
	if err != nil {
		return "", fmt.Errorf("%s: %w", target.address, err)
	}

	vr, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: target.typeName, Config: config})
	if err != nil {
		return "", fmt.Errorf("ValidateResourceConfig: %w", err)
	}
	if add(vr.Diagnostics) {
		return renderErrors(target.address, diags), nil
	}

	cp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: providerCfg})
	if err != nil {
		return "", fmt.Errorf("ConfigureProvider: %w", err)
	}
	if add(cp.Diagnostics) {
		return renderErrors(target.address, diags), nil
	}

	typ := s.Block.ValueType()
	prior, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, nil))
	if err != nil {
		return "", fmt.Errorf("encoding prior state: %w", err)
	}
	pr, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         target.typeName,
		PriorState:       &prior,
		ProposedNewState: proposed,
		Config:           config,
	})
	if err != nil {
		return "", fmt.Errorf("PlanResourceChange: %w", err)
	}
	add(pr.Diagnostics)
	return renderErrors(target.address, diags), nil
}

// blockDynamicValue converts an HCL body into the config value and the
// proposed new state for a create, which omits write-only attributes.
func blockDynamicValue(body *hclsyntax.Body, block *tfprotov6.SchemaBlock) (config, proposed *tfprotov6.DynamicValue, err error) {
	cfgObj, err := blockJSON(body, block, false)
	if err != nil {
		return nil, nil, err
	}
	propObj, err := blockJSON(body, block, true)
	if err != nil {
		return nil, nil, err
	}
	typ := block.ValueType()
	encode := func(obj map[string]json.RawMessage) (*tfprotov6.DynamicValue, error) {
		raw, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		val, err := tftypes.ValueFromJSONWithOpts(raw, typ, tftypes.ValueFromJSONOpts{})
		if err != nil {
			return nil, err
		}
		dv, err := tfprotov6.NewDynamicValue(typ, val)
		return &dv, err
	}
	if config, err = encode(cfgObj); err != nil {
		return nil, nil, err
	}
	if proposed, err = encode(propObj); err != nil {
		return nil, nil, err
	}
	return config, proposed, nil
}

func blockJSON(body *hclsyntax.Body, block *tfprotov6.SchemaBlock, dropWriteOnly bool) (map[string]json.RawMessage, error) {
	attrs := make(map[string]*tfprotov6.SchemaAttribute, len(block.Attributes))
	for _, a := range block.Attributes {
		attrs[a.Name] = a
	}
	nested := make(map[string]*tfprotov6.SchemaNestedBlock, len(block.BlockTypes))
	for _, b := range block.BlockTypes {
		nested[b.TypeName] = b
	}

	out := map[string]json.RawMessage{}
	for _, name := range slices.Sorted(maps.Keys(body.Attributes)) {
		attr := body.Attributes[name]
		s, ok := attrs[name]
		if !ok {
			return nil, fmt.Errorf("unsupported argument %q", name)
		}
		if s.Computed && !s.Optional && !s.Required {
			return nil, fmt.Errorf("argument %q is read-only", name)
		}
		v, diags := attr.Expr.Value(evalContext)
		if diags.HasErrors() {
			return nil, fmt.Errorf("evaluating %q: %s", name, diags.Error())
		}
		if !v.IsWhollyKnown() {
			return nil, fmt.Errorf("argument %q must use literal values", name)
		}
		if dropWriteOnly && s.WriteOnly {
			continue
		}
		raw, err := ctyjson.Marshal(v, v.Type())
		if err != nil {
			return nil, fmt.Errorf("encoding %q: %w", name, err)
		}
		out[name] = raw
	}
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if _, ok := body.Attributes[name]; !ok && attrs[name].Required {
			return nil, fmt.Errorf("missing required argument %q", name)
		}
	}

	grouped := map[string][]json.RawMessage{}
	for _, b := range body.Blocks {
		s, ok := nested[b.Type]
		if !ok {
			return nil, fmt.Errorf("unsupported block %q", b.Type)
		}
		obj, err := blockJSON(b.Body, s.Block, dropWriteOnly)
		if err != nil {
			return nil, fmt.Errorf("block %q: %w", b.Type, err)
		}
		raw, err := json.Marshal(obj)
		if err != nil {
			return nil, err
		}
		grouped[b.Type] = append(grouped[b.Type], raw)
	}
	for name, items := range grouped {
		switch nested[name].Nesting {
		case tfprotov6.SchemaNestedBlockNestingModeSingle, tfprotov6.SchemaNestedBlockNestingModeGroup:
			if len(items) != 1 {
				return nil, fmt.Errorf("block %q may appear only once", name)
			}
			out[name] = items[0]
		case tfprotov6.SchemaNestedBlockNestingModeList, tfprotov6.SchemaNestedBlockNestingModeSet:
			raw, err := json.Marshal(items)
			if err != nil {
				return nil, err
			}
			out[name] = raw
		default:
			return nil, fmt.Errorf("block %q uses an unsupported nesting mode", name)
		}
	}
	return out, nil
}

var evalContext = &hcl.EvalContext{
	Functions: map[string]function.Function{
		"jsonencode": stdlib.JSONEncodeFunc,
		"format":     stdlib.FormatFunc,
		"join":       stdlib.JoinFunc,
		"upper":      stdlib.UpperFunc,
		"lower":      stdlib.LowerFunc,
	},
	Variables: map[string]cty.Value{},
}

// renderErrors formats error diagnostics like Terraform CLI output, with the
// attribute path in the "with" line in place of the source snippet.
func renderErrors(address string, diags []*tfprotov6.Diagnostic) string {
	var b strings.Builder
	for _, d := range diags {
		if d == nil || d.Severity != tfprotov6.DiagnosticSeverityError {
			continue
		}
		_, _ = fmt.Fprintf(&b, "Error: %s\n\n", d.Summary)
		if address != "" {
			with := address
			if d.Attribute != nil {
				with += "." + attributePathString(d.Attribute)
			}
			_, _ = fmt.Fprintf(&b, "  with %s\n\n", with)
		}
		_, _ = fmt.Fprintf(&b, "%s\n\n", d.Detail)
	}
	return b.String()
}

func attributePathString(p *tftypes.AttributePath) string {
	var parts []string
	for _, step := range p.Steps() {
		switch s := step.(type) {
		case tftypes.AttributeName:
			parts = append(parts, string(s))
		case tftypes.ElementKeyString:
			parts = append(parts, fmt.Sprintf("[%q]", string(s)))
		case tftypes.ElementKeyInt:
			parts = append(parts, fmt.Sprintf("[%d]", int64(s)))
		default:
			parts = append(parts, "[*]")
		}
	}
	return strings.ReplaceAll(strings.Join(parts, "."), ".[", "[")
}
