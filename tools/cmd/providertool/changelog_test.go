// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseChangeFragment(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "valid with resource", content: "---\nkind: bug\nresource: sreagent_skill\n---\nFix a crash.\n"},
		{name: "valid without resource", content: "---\r\nkind: internal\r\n---\r\nSpeed up CI.\r\n"},
		{name: "missing front matter", content: "Fix a crash.\n", wantErr: "must start with"},
		{name: "unclosed front matter", content: "---\nkind: bug\nFix.\n", wantErr: "no closing"},
		{name: "unknown kind", content: "---\nkind: fix\n---\nFix.\n", wantErr: `kind "fix" must be one of breaking, feature, bug, docs, internal`},
		{name: "missing kind", content: "---\nresource: sreagent_skill\n---\nFix.\n", wantErr: `kind ""`},
		{name: "bad resource", content: "---\nkind: bug\nresource: skill\n---\nFix.\n", wantErr: "must look like sreagent_<name>"},
		{name: "unknown key", content: "---\nkind: bug\nissue: 12\n---\nFix.\n", wantErr: `unknown front matter key "issue"`},
		{name: "repeated key", content: "---\nkind: bug\nkind: docs\n---\nFix.\n", wantErr: "repeated"},
		{name: "empty body", content: "---\nkind: bug\n---\n\n", wantErr: "body is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseChangeFragment("x.md", tc.content)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestChangelogFragmentsRenderAndValidate(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(unreleasedChangesDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"b-skill-fix.md":    "---\nkind: bug\nresource: sreagent_skill\n---\nKeep tool order stable.\n",
		"a-hook-fix.md":     "---\nkind: bug\nresource: sreagent_hook\n---\nAccept upper-case names\nfrom the portal.\n",
		"nightly.md":        "---\nkind: internal\n---\nRun acceptance tests nightly.\n",
		"remove-old.md":     "---\nkind: breaking\nresource: sreagent_skill\n---\nRemove `legacy`.\n",
		"Bad_Name.md":       "---\nkind: bug\n---\nX.\n",
		"invalid-kind.md":   "---\nkind: chore\n---\nX.\n",
		".gitkeep":          "",
		"zz-docs-change.md": "---\nkind: docs\n---\nDocument OIDC setup.\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	frags, problems, err := loadChangeFragments(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 2 || !strings.Contains(problems[0], "Bad_Name.md: file name") || !strings.Contains(problems[1], `invalid-kind.md: kind "chore"`) {
		t.Errorf("problems = %q", problems)
	}

	got := renderReleaseNotes("v0.2.0", frags)
	want := "## v0.2.0\n" +
		"\n### Breaking changes\n\n- `sreagent_skill`: Remove `legacy`.\n" +
		"\n### Bug fixes\n\n- `sreagent_hook`: Accept upper-case names\n  from the portal.\n- `sreagent_skill`: Keep tool order stable.\n" +
		"\n### Documentation\n\n- Document OIDC setup.\n" +
		"\n### Internal\n\n- Run acceptance tests nightly.\n"
	if got != want {
		t.Errorf("release notes:\n%s\nwant:\n%s", got, want)
	}

	if got := renderReleaseNotes("v0.2.1", nil); !strings.Contains(got, "No user-facing changes") {
		t.Errorf("empty release notes = %q", got)
	}
}
