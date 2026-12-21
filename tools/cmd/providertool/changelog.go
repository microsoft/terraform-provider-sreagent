// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	changesDir           = ".changes"
	unreleasedChangesDir = ".changes/unreleased"
)

var (
	changelogKinds = []struct{ kind, title string }{
		{"breaking", "Breaking changes"},
		{"feature", "Features"},
		{"bug", "Bug fixes"},
		{"docs", "Documentation"},
		{"internal", "Internal"},
	}
	fragmentNameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.md$`)
	fragmentResourceRe = regexp.MustCompile(`^sreagent_[a-z0-9_]+$`)
	releaseVersionRe   = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
)

// changeFragment is one .changes/unreleased/<name>.md entry.
type changeFragment struct {
	file     string
	kind     string
	resource string
	body     string
}

// parseChangeFragment parses a fragment: a front matter block with a required
// kind and an optional resource, followed by a non-empty Markdown body.
func parseChangeFragment(file, content string) (changeFragment, error) {
	frag := changeFragment{file: file}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return frag, errors.New("must start with a '---' front matter line")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return frag, errors.New("front matter has no closing '---' line")
	}
	seen := map[string]bool{}
	for _, line := range lines[1:end] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return frag, fmt.Errorf("front matter line %q is not 'key: value'", line)
		}
		if seen[key] {
			return frag, fmt.Errorf("front matter key %q is repeated", key)
		}
		seen[key] = true
		switch key {
		case "kind":
			frag.kind = value
		case "resource":
			frag.resource = value
		default:
			return frag, fmt.Errorf("unknown front matter key %q (allowed: kind, resource)", key)
		}
	}
	if !validChangeKind(frag.kind) {
		return frag, fmt.Errorf("kind %q must be one of %s", frag.kind, strings.Join(changeKindNames(), ", "))
	}
	if frag.resource != "" && !fragmentResourceRe.MatchString(frag.resource) {
		return frag, fmt.Errorf("resource %q must look like sreagent_<name>", frag.resource)
	}
	frag.body = strings.TrimSpace(strings.Join(lines[end+1:], "\n"))
	if frag.body == "" {
		return frag, errors.New("body is empty; describe the change in one or two sentences")
	}
	return frag, nil
}

func validChangeKind(kind string) bool {
	for _, k := range changelogKinds {
		if k.kind == kind {
			return true
		}
	}
	return false
}

func changeKindNames() []string {
	names := make([]string, len(changelogKinds))
	for i, k := range changelogKinds {
		names[i] = k.kind
	}
	return names
}

// loadChangeFragments reads every fragment in .changes/unreleased. It returns
// the parsed fragments and one message per invalid file.
func loadChangeFragments(repoRoot string) ([]changeFragment, []string, error) {
	dir := filepath.Join(repoRoot, filepath.FromSlash(unreleasedChangesDir))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var frags []changeFragment
	var problems []string
	for _, e := range entries {
		rel := unreleasedChangesDir + "/" + e.Name()
		if e.IsDir() {
			problems = append(problems, rel+": directories are not allowed")
			continue
		}
		if e.Name() == ".gitkeep" {
			continue
		}
		if !fragmentNameRe.MatchString(e.Name()) {
			problems = append(problems, rel+": file name must be lowercase letters, digits, and hyphens ending in .md")
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		frag, err := parseChangeFragment(rel, string(raw))
		if err != nil {
			problems = append(problems, rel+": "+err.Error())
			continue
		}
		frags = append(frags, frag)
	}
	return frags, problems, nil
}

// renderReleaseNotes groups fragments by kind and returns Markdown notes.
func renderReleaseNotes(version string, frags []changeFragment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n", version)
	if len(frags) == 0 {
		b.WriteString("\nNo user-facing changes were recorded for this release.\n")
		return b.String()
	}
	for _, k := range changelogKinds {
		var group []changeFragment
		for _, f := range frags {
			if f.kind == k.kind {
				group = append(group, f)
			}
		}
		if len(group) == 0 {
			continue
		}
		sort.SliceStable(group, func(i, j int) bool {
			if group[i].resource != group[j].resource {
				return group[i].resource < group[j].resource
			}
			return group[i].file < group[j].file
		})
		fmt.Fprintf(&b, "\n### %s\n\n", k.title)
		for _, f := range group {
			body := strings.ReplaceAll(f.body, "\n", "\n  ")
			if f.resource != "" {
				fmt.Fprintf(&b, "- `%s`: %s\n", f.resource, body)
			} else {
				fmt.Fprintf(&b, "- %s\n", body)
			}
		}
	}
	return b.String()
}

func checkChangeFragments(repoRoot string) ([]string, error) {
	_, problems, err := loadChangeFragments(repoRoot)
	return problems, err
}

func runChangelogCmd(args []string) error {
	fs := flag.NewFlagSet("changelog", flag.ContinueOnError)
	version := fs.String("version", "", "Release version, for example v0.2.0 (required)")
	outPath := fs.String("o", "", "Write the release notes to this file instead of stdout")
	batch := fs.Bool("batch", false, "Write .changes/<version>.md and delete the unreleased fragments it includes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !releaseVersionRe.MatchString(*version) {
		return fmt.Errorf("-version %q must look like vX.Y.Z", *version)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}

	released := filepath.Join(repoRoot, changesDir, *version+".md")
	var notes string
	var frags []changeFragment
	if raw, err := os.ReadFile(released); err == nil {
		if *batch {
			return fmt.Errorf("%s/%s.md already exists", changesDir, *version)
		}
		notes = string(raw)
	} else {
		var problems []string
		frags, problems, err = loadChangeFragments(repoRoot)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return fmt.Errorf("invalid changelog fragments:\n  %s", strings.Join(problems, "\n  "))
		}
		notes = renderReleaseNotes(*version, frags)
	}

	if *batch {
		if err := os.WriteFile(released, []byte(notes), 0o600); err != nil {
			return err
		}
		for _, f := range frags {
			if err := os.Remove(filepath.Join(repoRoot, filepath.FromSlash(f.file))); err != nil {
				return err
			}
		}
		fmt.Printf("wrote %s/%s.md from %d fragment(s)\n", changesDir, *version, len(frags))
		return nil
	}
	if *outPath != "" {
		return os.WriteFile(*outPath, []byte(notes), 0o600)
	}
	fmt.Print(notes)
	return nil
}
