// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"embed"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

//go:embed templates/*.tmpl
var scaffoldTemplatesFS embed.FS

var snakeNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

type scaffoldData struct {
	Snake           string // e.g. alert_rule
	PluralSnake     string // e.g. alert_rules
	Pascal          string // e.g. AlertRule
	PluralPascal    string // e.g. AlertRules
	Camel           string // e.g. alertRule
	PluralCamel     string // e.g. alertRules
	Noun            string // e.g. alert rule
	PluralNoun      string // e.g. alert rules
	TitleNoun       string // e.g. Alert rule
	TitlePluralNoun string // e.g. Alert rules
	TitlePascalNoun string // e.g. Alert Rule
	PluralTitleNoun string // e.g. Alert Rules
	Kebab           string // e.g. alert-rule
	APIPath         string // e.g. /api/v2/extendedAgent/alertRules
	WireType        string // e.g. AlertRule
}

type scaffoldFileSpec struct {
	tmplName string
	relPath  string
	isGo     bool
}

func runScaffoldCmd(args []string) error {
	fs := flag.NewFlagSet("scaffold", flag.ContinueOnError)
	name := fs.String("name", "", "Snake-case resource name without sreagent_ prefix (for example alert_rule)")
	apiPath := fs.String("path", "", "Data-plane API base path (for example /api/v2/extendedAgent/alertRules)")
	wireType := fs.String("wire-type", "", "Wire envelope type value (for example AlertRule)")
	dir := fs.String("dir", "", "Target repository root directory (defaults to detected repository root)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	targetDir := strings.TrimSpace(*dir)
	if targetDir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		targetDir, err = findRepoRoot(cwd)
		if err != nil {
			return err
		}
	}

	created, data, err := scaffoldResource(targetDir, *name, *apiPath, *wireType)
	if err != nil {
		return err
	}

	fmt.Printf("Scaffolded %d files for sreagent_%s:\n", len(created), data.Snake)
	for _, rel := range created {
		fmt.Printf("  %s\n", rel)
	}
	fmt.Printf(`
Next steps:
1. Wire %s.NewResource, %s.NewDataSource, and %s.NewListDataSource into internal/provider/provider.go.
2. Add sreagent_%s to the Resources list in README.md.
3. Probe the live API on a dev agent (prefix test names with tfprobe-), update schema/properties/tests, and run:
   go run -C tools ./cmd/providertool check -fix
`, data.Snake, data.Snake, data.Snake, data.Snake)

	return nil
}

func scaffoldResource(repoRoot, name, apiPath, wireType string) ([]string, scaffoldData, error) {
	name = strings.TrimSpace(name)
	apiPath = strings.TrimSpace(apiPath)
	wireType = strings.TrimSpace(wireType)

	if !snakeNamePattern.MatchString(name) {
		return nil, scaffoldData{}, fmt.Errorf("invalid -name %q: must be lowercase snake_case matching %s", name, snakeNamePattern.String())
	}
	if !strings.HasPrefix(apiPath, "/api/v2/") || strings.HasSuffix(apiPath, "/") {
		return nil, scaffoldData{}, fmt.Errorf("invalid -path %q: must start with /api/v2/ and have no trailing slash", apiPath)
	}
	if wireType == "" {
		return nil, scaffoldData{}, errors.New("-wire-type is required")
	}

	data := buildScaffoldData(name, apiPath, wireType)

	specs := []scaffoldFileSpec{
		{tmplName: "spec.md.tmpl", relPath: filepath.ToSlash(filepath.Join("spec", "resources", data.Snake+".md"))},
		{tmplName: "client.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "provider", "client", data.PluralSnake+".go")), isGo: true},
		{tmplName: "client_test.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "provider", "client", data.PluralSnake+"_test.go")), isGo: true},
		{tmplName: "schema.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "schema.go")), isGo: true},
		{tmplName: "model.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "model.go")), isGo: true},
		{tmplName: "resource.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "resource.go")), isGo: true},
		{tmplName: "data_source.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "data_source.go")), isGo: true},
		{tmplName: "list_data_source.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "list_data_source.go")), isGo: true},
		{tmplName: "resource_test.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "resource_test.go")), isGo: true},
		{tmplName: "resource_acc_test.go.tmpl", relPath: filepath.ToSlash(filepath.Join("internal", "services", data.Snake, "resource_acc_test.go")), isGo: true},
		{tmplName: "example_resource.tf.tmpl", relPath: filepath.ToSlash(filepath.Join("examples", "resources", "sreagent_"+data.Snake, "resource.tf"))},
		{tmplName: "example_import.sh.tmpl", relPath: filepath.ToSlash(filepath.Join("examples", "resources", "sreagent_"+data.Snake, "import.sh"))},
		{tmplName: "example_data_source.tf.tmpl", relPath: filepath.ToSlash(filepath.Join("examples", "data-sources", "sreagent_"+data.Snake, "data-source.tf"))},
		{tmplName: "example_list_data_source.tf.tmpl", relPath: filepath.ToSlash(filepath.Join("examples", "data-sources", "sreagent_"+data.PluralSnake, "data-source.tf"))},
	}

	// Refuse to overwrite any existing file before writing anything.
	for _, spec := range specs {
		abs := filepath.Join(repoRoot, filepath.FromSlash(spec.relPath))
		if _, err := os.Stat(abs); err == nil {
			return nil, scaffoldData{}, fmt.Errorf("refusing to overwrite existing file: %s", spec.relPath)
		}
	}

	tmpls, err := template.ParseFS(scaffoldTemplatesFS, "templates/*.tmpl")
	if err != nil {
		return nil, scaffoldData{}, fmt.Errorf("parsing embedded templates: %w", err)
	}

	created := make([]string, 0, len(specs))
	for _, spec := range specs {
		var buf bytes.Buffer
		if err := tmpls.ExecuteTemplate(&buf, spec.tmplName, data); err != nil {
			return nil, scaffoldData{}, fmt.Errorf("rendering %s: %w", spec.tmplName, err)
		}

		content := buf.Bytes()
		if spec.isGo {
			formatted, err := format.Source(content)
			if err != nil {
				return nil, scaffoldData{}, fmt.Errorf("formatting generated Go file %s: %w", spec.relPath, err)
			}
			content = formatted
		}

		abs := filepath.Join(repoRoot, filepath.FromSlash(spec.relPath))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, scaffoldData{}, err
		}
		if err := os.WriteFile(abs, content, 0o644); err != nil {
			return nil, scaffoldData{}, err
		}
		created = append(created, spec.relPath)
	}

	return created, data, nil
}

func buildScaffoldData(snake, apiPath, wireType string) scaffoldData {
	pluralSnake := pluralizeResourceName(snake)
	pascal := snakeToPascal(snake)
	pluralPascal := snakeToPascal(pluralSnake)
	camel := lowerFirst(pascal)
	pluralCamel := lowerFirst(pluralPascal)
	noun := strings.ReplaceAll(snake, "_", " ")
	pluralNoun := strings.ReplaceAll(pluralSnake, "_", " ")
	titleNoun := snakeToSentenceCase(snake)
	titlePluralNoun := snakeToSentenceCase(pluralSnake)
	titlePascalNoun := snakeToTitleWords(snake)
	pluralTitleNoun := snakeToTitleWords(pluralSnake)
	kebab := strings.ReplaceAll(snake, "_", "-")

	return scaffoldData{
		Snake:           snake,
		PluralSnake:     pluralSnake,
		Pascal:          pascal,
		PluralPascal:    pluralPascal,
		Camel:           camel,
		PluralCamel:     pluralCamel,
		Noun:            noun,
		PluralNoun:      pluralNoun,
		TitleNoun:       titleNoun,
		TitlePluralNoun: titlePluralNoun,
		TitlePascalNoun: titlePascalNoun,
		PluralTitleNoun: pluralTitleNoun,
		Kebab:           kebab,
		APIPath:         apiPath,
		WireType:        wireType,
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

var commonAcronyms = map[string]string{
	"api":  "API",
	"http": "HTTP",
	"id":   "ID",
	"mcp":  "MCP",
	"rbac": "RBAC",
	"sre":  "SRE",
	"url":  "URL",
	"vnet": "VNet",
}

func snakeToPascal(snake string) string {
	parts := strings.Split(snake, "_")
	var b strings.Builder
	for _, part := range parts {
		if part == "" {
			continue
		}
		if acr, ok := commonAcronyms[part]; ok {
			b.WriteString(acr)
			continue
		}
		b.WriteString(upperFirst(part))
	}
	return b.String()
}

func snakeToTitleWords(snake string) string {
	parts := strings.Split(snake, "_")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if acr, ok := commonAcronyms[part]; ok {
			out = append(out, acr)
			continue
		}
		out = append(out, upperFirst(part))
	}
	return strings.Join(out, " ")
}

func snakeToSentenceCase(snake string) string {
	parts := strings.Split(snake, "_")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if acr, ok := commonAcronyms[part]; ok {
			out = append(out, acr)
			continue
		}
		if len(out) == 0 {
			out = append(out, upperFirst(part))
		} else {
			out = append(out, part)
		}
	}
	return strings.Join(out, " ")
}

func upperFirst(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	// Lowercase leading acronym run (e.g., HTTPTrigger -> httpTrigger).
	i := 0
	for i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
		i++
	}
	if i == 0 {
		return s
	}
	if i == 1 || i == len(s) {
		return strings.ToLower(s[:i]) + s[i:]
	}
	return strings.ToLower(s[:i-1]) + s[i-1:]
}
