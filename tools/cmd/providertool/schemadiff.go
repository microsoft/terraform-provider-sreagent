// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

const (
	providerRegistryAddress = "registry.terraform.io/microsoft/sreagent"
	schemaBaselinePath      = "schema/baseline.json"
	schemaExceptionsPath    = "schema/exceptions.json"
)

// schemaSnapshot is the committed, description-free form of
// `terraform providers schema -json` that schema-diff compares against.
type schemaSnapshot struct {
	Version     string                  `json:"version"`
	Provider    *schemaBlock            `json:"provider"`
	Resources   map[string]*schemaBlock `json:"resources"`
	DataSources map[string]*schemaBlock `json:"data_sources"`
}

type schemaBlock struct {
	Attributes map[string]*schemaAttribute   `json:"attributes,omitempty"`
	Blocks     map[string]*schemaNestedBlock `json:"blocks,omitempty"`
}

type schemaAttribute struct {
	Type      json.RawMessage     `json:"type,omitempty"`
	Nested    *schemaNestedObject `json:"nested,omitempty"`
	Required  bool                `json:"required,omitempty"`
	Optional  bool                `json:"optional,omitempty"`
	Computed  bool                `json:"computed,omitempty"`
	Sensitive bool                `json:"sensitive,omitempty"`
	WriteOnly bool                `json:"write_only,omitempty"`
}

type schemaNestedObject struct {
	NestingMode string                      `json:"nesting_mode"`
	Attributes  map[string]*schemaAttribute `json:"attributes"`
}

type schemaNestedBlock struct {
	NestingMode string      `json:"nesting_mode"`
	MinItems    int         `json:"min_items,omitempty"`
	MaxItems    int         `json:"max_items,omitempty"`
	Block       schemaBlock `json:"block"`
}

// tfSchemaJSON mirrors the parts of `terraform providers schema -json` that
// the snapshot keeps.
type tfSchemaJSON struct {
	ProviderSchemas map[string]struct {
		Provider          struct{ Block tfBlock }            `json:"provider"`
		ResourceSchemas   map[string]struct{ Block tfBlock } `json:"resource_schemas"`
		DataSourceSchemas map[string]struct{ Block tfBlock } `json:"data_source_schemas"`
	} `json:"provider_schemas"`
}

type tfBlock struct {
	Attributes map[string]tfAttribute `json:"attributes"`
	BlockTypes map[string]struct {
		NestingMode string  `json:"nesting_mode"`
		MinItems    int     `json:"min_items"`
		MaxItems    int     `json:"max_items"`
		Block       tfBlock `json:"block"`
	} `json:"block_types"`
}

type tfAttribute struct {
	Type       json.RawMessage `json:"type"`
	NestedType *struct {
		NestingMode string                 `json:"nesting_mode"`
		Attributes  map[string]tfAttribute `json:"attributes"`
	} `json:"nested_type"`
	Required  bool `json:"required"`
	Optional  bool `json:"optional"`
	Computed  bool `json:"computed"`
	Sensitive bool `json:"sensitive"`
	WriteOnly bool `json:"write_only"`
}

// snapshotFromTerraformJSON converts `terraform providers schema -json` output
// for this provider into a schemaSnapshot.
func snapshotFromTerraformJSON(raw []byte, version string) (*schemaSnapshot, error) {
	var doc tfSchemaJSON
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("decoding provider schema JSON: %w", err)
	}
	ps, ok := doc.ProviderSchemas[providerRegistryAddress]
	if !ok {
		return nil, fmt.Errorf("provider schema JSON has no entry for %s", providerRegistryAddress)
	}
	snap := &schemaSnapshot{
		Version:     version,
		Provider:    convertBlock(ps.Provider.Block),
		Resources:   map[string]*schemaBlock{},
		DataSources: map[string]*schemaBlock{},
	}
	for name, s := range ps.ResourceSchemas {
		snap.Resources[name] = convertBlock(s.Block)
	}
	for name, s := range ps.DataSourceSchemas {
		snap.DataSources[name] = convertBlock(s.Block)
	}
	return snap, nil
}

func convertBlock(b tfBlock) *schemaBlock {
	out := &schemaBlock{}
	if len(b.Attributes) > 0 {
		out.Attributes = convertAttributes(b.Attributes)
	}
	if len(b.BlockTypes) > 0 {
		out.Blocks = map[string]*schemaNestedBlock{}
		for name, bt := range b.BlockTypes {
			out.Blocks[name] = &schemaNestedBlock{
				NestingMode: bt.NestingMode,
				MinItems:    bt.MinItems,
				MaxItems:    bt.MaxItems,
				Block:       *convertBlock(bt.Block),
			}
		}
	}
	return out
}

func convertAttributes(attrs map[string]tfAttribute) map[string]*schemaAttribute {
	out := make(map[string]*schemaAttribute, len(attrs))
	for name, a := range attrs {
		sa := &schemaAttribute{
			Required:  a.Required,
			Optional:  a.Optional,
			Computed:  a.Computed,
			Sensitive: a.Sensitive,
			WriteOnly: a.WriteOnly,
		}
		if len(a.Type) > 0 {
			var buf bytes.Buffer
			if err := json.Compact(&buf, a.Type); err == nil {
				sa.Type = buf.Bytes()
			} else {
				sa.Type = a.Type
			}
		}
		if a.NestedType != nil {
			sa.Nested = &schemaNestedObject{
				NestingMode: a.NestedType.NestingMode,
				Attributes:  convertAttributes(a.NestedType.Attributes),
			}
		}
		out[name] = sa
	}
	return out
}

// schemaFinding is one breaking change between the baseline and the current schema.
type schemaFinding struct {
	ID     string
	Detail string
}

func (f schemaFinding) String() string {
	if f.Detail == "" {
		return f.ID
	}
	return f.ID + " (" + f.Detail + ")"
}

// diffSchemas returns breaking changes from old to cur, sorted by ID.
//
// Rules: removed resource, data source, attribute, or block; attribute type or
// nesting change; Optional to Required; a new Required attribute; and an
// attribute that users could set becoming Computed only. Plan modifiers such
// as RequiresReplace are not part of the schema JSON, so a new
// RequiresReplace cannot be detected here.
func diffSchemas(old, cur *schemaSnapshot) []schemaFinding {
	var out []schemaFinding
	if old.Provider != nil && cur.Provider != nil {
		out = append(out, diffBlock("provider", old.Provider, cur.Provider)...)
	}
	out = append(out, diffBlockMap("resource", old.Resources, cur.Resources)...)
	out = append(out, diffBlockMap("data", old.DataSources, cur.DataSources)...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func diffBlockMap(kind string, old, cur map[string]*schemaBlock) []schemaFinding {
	var out []schemaFinding
	for name, ob := range old {
		cb, ok := cur[name]
		if !ok {
			rule := "removed-resource"
			if kind == "data" {
				rule = "removed-data-source"
			}
			out = append(out, schemaFinding{ID: rule + ": " + kind + "." + name})
			continue
		}
		out = append(out, diffBlock(kind+"."+name, ob, cb)...)
	}
	return out
}

func diffBlock(addr string, old, cur *schemaBlock) []schemaFinding {
	out := diffAttributes(addr, old.Attributes, cur.Attributes)
	for name, ob := range old.Blocks {
		p := addr + "." + name
		cb, ok := cur.Blocks[name]
		if !ok {
			if _, nowAttr := cur.Attributes[name]; nowAttr {
				out = append(out, schemaFinding{ID: "nesting-changed: " + p, Detail: "block became an attribute"})
			} else {
				out = append(out, schemaFinding{ID: "removed-attribute: " + p, Detail: "block removed"})
			}
			continue
		}
		if ob.NestingMode != cb.NestingMode {
			out = append(out, schemaFinding{ID: "nesting-changed: " + p, Detail: ob.NestingMode + " -> " + cb.NestingMode})
			continue
		}
		if cb.MinItems > ob.MinItems {
			out = append(out, schemaFinding{ID: "optional-to-required: " + p, Detail: fmt.Sprintf("min_items %d -> %d", ob.MinItems, cb.MinItems)})
		}
		out = append(out, diffBlock(p, &ob.Block, &cb.Block)...)
	}
	for name, cb := range cur.Blocks {
		if _, existed := old.Blocks[name]; !existed && cb.MinItems > 0 {
			if _, wasAttr := old.Attributes[name]; !wasAttr {
				out = append(out, schemaFinding{ID: "new-required: " + addr + "." + name, Detail: "new block with min_items > 0"})
			}
		}
	}
	return out
}

func diffAttributes(addr string, old, cur map[string]*schemaAttribute) []schemaFinding {
	var out []schemaFinding
	for name, oa := range old {
		p := addr + "." + name
		ca, ok := cur[name]
		if !ok {
			out = append(out, schemaFinding{ID: "removed-attribute: " + p})
			continue
		}
		switch {
		case (oa.Nested == nil) != (ca.Nested == nil):
			out = append(out, schemaFinding{ID: "nesting-changed: " + p, Detail: "nested attribute changed to or from a plain attribute"})
		case oa.Nested != nil && oa.Nested.NestingMode != ca.Nested.NestingMode:
			out = append(out, schemaFinding{ID: "nesting-changed: " + p, Detail: oa.Nested.NestingMode + " -> " + ca.Nested.NestingMode})
		case oa.Nested == nil && !sameJSON(oa.Type, ca.Type):
			out = append(out, schemaFinding{ID: "type-changed: " + p, Detail: compactJSON(oa.Type) + " -> " + compactJSON(ca.Type)})
		}
		configurable := oa.Required || oa.Optional
		switch {
		case !oa.Required && ca.Required:
			out = append(out, schemaFinding{ID: "optional-to-required: " + p})
		case configurable && !ca.Required && !ca.Optional:
			out = append(out, schemaFinding{ID: "no-longer-configurable: " + p, Detail: "now Computed only"})
		}
		if oa.Nested != nil && ca.Nested != nil && oa.Nested.NestingMode == ca.Nested.NestingMode {
			out = append(out, diffAttributes(p, oa.Nested.Attributes, ca.Nested.Attributes)...)
		}
	}
	for name, ca := range cur {
		if _, existed := old[name]; !existed && ca.Required {
			out = append(out, schemaFinding{ID: "new-required: " + addr + "." + name})
		}
	}
	return out
}

func compactJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return string(raw)
	}
	return buf.String()
}

// sameJSON reports whether a and b encode the same JSON value, ignoring
// whitespace, so an indented baseline matches compact Terraform output.
func sameJSON(a, b json.RawMessage) bool {
	var ca, cb bytes.Buffer
	if json.Compact(&ca, a) != nil || json.Compact(&cb, b) != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(ca.Bytes(), cb.Bytes())
}

// schemaException is one reviewed breaking change that schema-diff accepts.
type schemaException struct {
	Finding string `json:"finding"`
	Reason  string `json:"reason"`
}

func loadSchemaExceptions(path string) ([]schemaException, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ex []schemaException
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ex); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", filepath.Base(path), err)
	}
	return ex, nil
}

// applySchemaExceptions removes accepted findings. It reports exceptions
// without a reason, duplicates, and exceptions that match no finding.
func applySchemaExceptions(findings []schemaFinding, exceptions []schemaException) (remaining []schemaFinding, problems []string) {
	accepted := map[string]bool{}
	for _, ex := range exceptions {
		id := strings.TrimSpace(ex.Finding)
		switch {
		case id == "":
			problems = append(problems, "exception with an empty finding")
			continue
		case strings.TrimSpace(ex.Reason) == "":
			problems = append(problems, fmt.Sprintf("exception %q has no reason", id))
		case accepted[id]:
			problems = append(problems, fmt.Sprintf("exception %q is listed twice", id))
		}
		accepted[id] = true
	}
	used := map[string]bool{}
	for _, f := range findings {
		if accepted[f.ID] {
			used[f.ID] = true
			continue
		}
		remaining = append(remaining, f)
	}
	for _, ex := range exceptions {
		id := strings.TrimSpace(ex.Finding)
		if id != "" && !used[id] {
			problems = append(problems, fmt.Sprintf("exception %q matches no finding; remove it", id))
		}
	}
	sort.Strings(problems)
	return remaining, problems
}

func loadSchemaSnapshot(path string) (*schemaSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snap schemaSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", filepath.Base(path), err)
	}
	return &snap, nil
}

func writeSchemaSnapshot(path string, snap *schemaSnapshot) error {
	raw, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o600)
}

// checkSchemaCompatibility compares the current provider schema JSON with the
// committed baseline and exceptions under repoRoot.
func checkSchemaCompatibility(w io.Writer, repoRoot string, currentJSON []byte) error {
	base, err := loadSchemaSnapshot(filepath.Join(repoRoot, filepath.FromSlash(schemaBaselinePath)))
	if err != nil {
		return fmt.Errorf("loading schema baseline: %w", err)
	}
	cur, err := snapshotFromTerraformJSON(currentJSON, "current")
	if err != nil {
		return err
	}
	exceptions, err := loadSchemaExceptions(filepath.Join(repoRoot, filepath.FromSlash(schemaExceptionsPath)))
	if err != nil {
		return err
	}
	findings, problems := applySchemaExceptions(diffSchemas(base, cur), exceptions)
	for _, f := range findings {
		_, _ = fmt.Fprintf(w, "  breaking: %s\n", f)
	}
	for _, p := range problems {
		_, _ = fmt.Fprintf(w, "  %s: %s\n", schemaExceptionsPath, p)
	}
	switch {
	case len(findings) > 0:
		return fmt.Errorf("found %d breaking schema change(s) since %s; restore compatibility or add a reviewed entry to %s", len(findings), base.Version, schemaExceptionsPath)
	case len(problems) > 0:
		return fmt.Errorf("found %d problem(s) in %s", len(problems), schemaExceptionsPath)
	}
	_, _ = fmt.Fprintf(w, "  no breaking schema changes since %s\n", base.Version)
	return nil
}

// providerBuild builds the provider binary once per check run and dumps its
// schema with `terraform providers schema -json` through dev_overrides. The
// docs, example validation, and schema compatibility steps share it.
type providerBuild struct {
	ctx    context.Context
	srcDir string

	buildOnce sync.Once
	tempDir   string
	env       []string
	buildErr  error

	schemaOnce sync.Once
	schemaJSON []byte
	schemaErr  error
}

func newProviderBuild(ctx context.Context, srcDir string) *providerBuild {
	return &providerBuild{ctx: ctx, srcDir: srcDir}
}

// terraformEnv returns the environment that points Terraform at the built
// binary, and the temp directory that holds it.
func (b *providerBuild) terraformEnv() ([]string, string, error) {
	b.buildOnce.Do(func() {
		b.tempDir, b.buildErr = os.MkdirTemp("", "sreagent-check-*")
		if b.buildErr != nil {
			return
		}
		binDir := filepath.Join(b.tempDir, "bin")
		if b.buildErr = os.MkdirAll(binDir, 0o755); b.buildErr != nil {
			return
		}
		binName := "terraform-provider-sreagent"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		out, err := runCaptured(b.ctx, b.srcDir, nil, "go", "build", "-o", filepath.Join(binDir, binName), ".")
		if err != nil {
			b.buildErr = fmt.Errorf("building temporary provider binary: %w\n%s", err, out)
			return
		}
		tfrcPath := filepath.Join(b.tempDir, "dev.tfrc")
		tfrc := fmt.Sprintf("provider_installation {\n  dev_overrides {\n    %q = %q\n  }\n  direct {}\n}\n", providerRegistryAddress, filepath.ToSlash(binDir))
		if b.buildErr = os.WriteFile(tfrcPath, []byte(tfrc), 0o600); b.buildErr != nil {
			return
		}
		b.env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+tfrcPath)
	})
	return b.env, b.tempDir, b.buildErr
}

// providersSchemaJSON returns `terraform providers schema -json` output for
// the built provider.
func (b *providerBuild) providersSchemaJSON() ([]byte, error) {
	b.schemaOnce.Do(func() {
		env, tempDir, err := b.terraformEnv()
		if err != nil {
			b.schemaErr = err
			return
		}
		dir := filepath.Join(tempDir, "schema")
		if b.schemaErr = os.MkdirAll(dir, 0o755); b.schemaErr != nil {
			return
		}
		cfg := "terraform {\n  required_providers {\n    sreagent = {\n      source = \"microsoft/sreagent\"\n    }\n  }\n}\n"
		if b.schemaErr = os.WriteFile(filepath.Join(dir, "main.tf"), []byte(cfg), 0o600); b.schemaErr != nil {
			return
		}
		stdout, stderr, err := runCapturedStdout(b.ctx, dir, env, "terraform", "providers", "schema", "-json")
		if err != nil {
			b.schemaErr = fmt.Errorf("terraform providers schema -json: %w: %s", err, strings.TrimSpace(stderr))
			return
		}
		b.schemaJSON = []byte(stdout)
	})
	return b.schemaJSON, b.schemaErr
}

func (b *providerBuild) cleanup() {
	if b.tempDir != "" {
		_ = os.RemoveAll(b.tempDir)
	}
}

// tfplugindocsSchemaFile writes the schema JSON with the provider keyed by its
// short name, which `tfplugindocs generate --providers-schema` looks up.
func (b *providerBuild) tfplugindocsSchemaFile() (string, error) {
	raw, err := b.providersSchemaJSON()
	if err != nil {
		return "", err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("decoding provider schema JSON: %w", err)
	}
	var schemas map[string]json.RawMessage
	if err := json.Unmarshal(doc["provider_schemas"], &schemas); err != nil {
		return "", fmt.Errorf("decoding provider_schemas: %w", err)
	}
	ps, ok := schemas[providerRegistryAddress]
	if !ok {
		return "", fmt.Errorf("provider schema JSON has no entry for %s", providerRegistryAddress)
	}
	doc["provider_schemas"], err = json.Marshal(map[string]json.RawMessage{"sreagent": ps})
	if err != nil {
		return "", err
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	path := filepath.Join(b.tempDir, "tfplugindocs-schema.json")
	return path, os.WriteFile(path, out, 0o600)
}

func runSchemaDiffCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("schema-diff", flag.ContinueOnError)
	write := fs.Bool("write", false, "Write the schema of -ref (or the working tree) to "+schemaBaselinePath+" instead of comparing")
	ref := fs.String("ref", "", "Git ref (for example a release tag) to build instead of the working tree")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}

	srcDir := repoRoot
	version := "working tree"
	if *ref != "" {
		tmp, err := os.MkdirTemp("", "sreagent-ref-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		if err := exportGitRef(ctx, repoRoot, *ref, tmp); err != nil {
			return err
		}
		srcDir = tmp
		version = *ref
	}

	build := newProviderBuild(ctx, srcDir)
	defer build.cleanup()
	raw, err := build.providersSchemaJSON()
	if err != nil {
		return err
	}
	if *write {
		snap, err := snapshotFromTerraformJSON(raw, version)
		if err != nil {
			return err
		}
		dst := filepath.Join(repoRoot, filepath.FromSlash(schemaBaselinePath))
		if err := writeSchemaSnapshot(dst, snap); err != nil {
			return err
		}
		fmt.Printf("wrote %s from %s (%d resources, %d data sources)\n", schemaBaselinePath, version, len(snap.Resources), len(snap.DataSources))
		return nil
	}
	return checkSchemaCompatibility(os.Stdout, repoRoot, raw)
}

// exportGitRef extracts the tree of ref into dst with `git archive`.
func exportGitRef(ctx context.Context, repoRoot, ref, dst string) error {
	stdout, stderr, err := runCapturedStdout(ctx, repoRoot, nil, "git", "archive", "--format=tar", ref)
	if err != nil {
		return fmt.Errorf("git archive %s: %w: %s", ref, err, strings.TrimSpace(stderr))
	}
	tr := tar.NewReader(strings.NewReader(stdout))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading git archive: %w", err)
		}
		name := filepath.FromSlash(hdr.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("git archive entry %q escapes the target directory", hdr.Name)
		}
		target := filepath.Join(dst, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, data, 0o600); err != nil {
				return err
			}
		}
	}
}
