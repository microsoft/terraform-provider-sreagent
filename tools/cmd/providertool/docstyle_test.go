// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsCustomMarkdownFile(t *testing.T) {
	t.Parallel()

	cases := []struct {
		path string
		want bool
	}{
		{"README.md", true},
		{"REVIEW.md", true},
		{"SUPPORT.md", true},
		{".github/copilot-instructions.md", true},
		{".github/instructions/docs-style.instructions.md", true},
		{"spec/resources/README.md", true},
		{"spec/resources/hook.md", true},
		{"CONTRIBUTING.md", false},
		{"SECURITY.md", false},
		{"CODE_OF_CONDUCT.md", false},
		{"LICENSE", false},
		{"docs/index.md", false},
		{"docs/resources/hook.md", false},
		{"internal/services/hook/schema.go", false},
	}

	for _, tc := range cases {
		if got := isCustomMarkdownFile(tc.path); got != tc.want {
			t.Errorf("isCustomMarkdownFile(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestCheckDocStyleContent_CleanAndFencedCode(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# Provider Documentation",
		"",
		"Use plain ASCII punctuation in prose (commas, periods, and hyphens).",
		"",
		"```markdown",
		"Inside a fenced block, an em dash \u2014 or phrase like seamlessly is ignored.",
		"```",
		"",
		"~~~text",
		"Tilde fences also ignore curly quotes \u201cquoted\u201d and game-changer.",
		"~~~",
		"",
		"Regular text after fences stays clean.",
	}, "\n")

	issues := checkDocStyleContent("README.md", content)
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues, got %d: %v", len(issues), issues)
	}
}

func TestCheckDocStyleContent_FlagsTypographyAndPhrases(t *testing.T) {
	t.Parallel()

	content := strings.Join([]string{
		"# Style Failures",
		"Line with em dash \u2014 here.",
		"Line with en dash \u2013 here.",
		"Line with curly double \u201cquotes\u201d.",
		"Line with curly single \u2018quote\u2019.",
		"Line with ellipsis\u2026",
		"Line with non-breaking\u00a0space.",
		"This feature works seamlessly and is a game-changer.",
		"At its core, it is worth noting that we delve into best-in-class tools.",
		"In today's fast-paced environments, cutting-edge and world-class claims fail.",
		"It's not just a tool, it's a paradigm shift when it comes to synergy.",
	}, "\n")

	issues := checkDocStyleContent("README.md", content)

	wantSubstrings := []string{
		"docs-style: README.md:2: replace em dash",
		"docs-style: README.md:3: replace en dash",
		"docs-style: README.md:4: replace curly double quote",
		"docs-style: README.md:5: replace curly single quote",
		"docs-style: README.md:6: replace ellipsis character",
		"docs-style: README.md:7: replace non-breaking space",
		`docs-style: README.md:8: avoid promotional or filler phrase "game-changer"`,
		`docs-style: README.md:8: avoid promotional or filler phrase "seamlessly"`,
		`docs-style: README.md:9: avoid promotional or filler phrase "at its core"`,
		`docs-style: README.md:9: avoid promotional or filler phrase "it is worth noting"`,
		`docs-style: README.md:9: avoid promotional or filler phrase "delve into"`,
		`docs-style: README.md:9: avoid promotional or filler phrase "best-in-class"`,
		`docs-style: README.md:10: avoid promotional or filler phrase "cutting-edge"`,
		`docs-style: README.md:10: avoid promotional or filler phrase "world-class"`,
		`docs-style: README.md:10: avoid promotional or filler phrase "in today's fast-paced"`,
		`docs-style: README.md:11: avoid promotional or filler phrase "paradigm shift"`,
		`docs-style: README.md:11: avoid promotional or filler phrase "when it comes to"`,
		`docs-style: README.md:11: avoid promotional or filler phrase "synergy"`,
		`docs-style: README.md:11: avoid promotional or filler phrase "not X, it's Y construction"`,
	}

	rendered := make([]string, len(issues))
	for i, iss := range issues {
		rendered[i] = iss.String()
	}
	joined := strings.Join(rendered, "\n")

	for _, want := range wantSubstrings {
		if !strings.Contains(joined, want) {
			t.Errorf("expected issue containing %q, got:\n%s", want, joined)
		}
	}
}

func TestCheckDocStyle_GeneratedDocsSmartPunctuationOnly(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	resourcesDir := filepath.Join(tmp, "docs", "resources")
	if err := os.MkdirAll(resourcesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Normal generated tfplugindocs Markdown (including ASCII punctuation,
	// YAML frontmatter, fenced HCL, and a phrase that is only disallowed in
	// custom prose) must pass.
	cleanDoc := strings.Join([]string{
		"---",
		`page_title: "sreagent_clean Resource - sreagent"`,
		"---",
		"",
		"# sreagent_clean (Resource)",
		"",
		"Manages a clean resource and integrates seamlessly with the data plane.",
		"",
		"```terraform",
		`resource "sreagent_clean" "example" {`,
		"  # Em dash inside fenced HCL \u2014 ignored.",
		`  name = "example"`,
		"}",
		"```",
		"",
		"## Schema",
		"",
		"### Required",
		"",
		"- `name` (String) Resource name.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(resourcesDir, "clean.md"), []byte(cleanDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	issues, err := checkDocStyle(tmp)
	if err != nil {
		t.Fatalf("checkDocStyle() on clean generated doc error: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("expected 0 issues for clean generated Markdown, got %d: %v", len(issues), issues)
	}

	// Smart punctuation (such as an em dash from a Go MarkdownDescription) in
	// docs/resources/foo.md must be flagged.
	badDoc := strings.Join([]string{
		"---",
		`page_title: "sreagent_foo Resource - sreagent"`,
		"---",
		"",
		"# sreagent_foo (Resource)",
		"",
		"Manages foo resources \u2014 including nested attributes.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(resourcesDir, "foo.md"), []byte(badDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	issues, err = checkDocStyle(tmp)
	if err != nil {
		t.Fatalf("checkDocStyle() on bad generated doc error: %v", err)
	}
	if len(issues) != 1 {
		t.Fatalf("expected 1 issue for em dash in docs/resources/foo.md, got %d: %v", len(issues), issues)
	}
	want := "docs-style: docs/resources/foo.md:7: replace em dash"
	if !strings.Contains(issues[0].String(), want) {
		t.Errorf("got issue %q, want substring %q", issues[0].String(), want)
	}
}
