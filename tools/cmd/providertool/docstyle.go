// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type docStyleIssue struct {
	Path    string
	Line    int
	Message string
}

func (i docStyleIssue) String() string {
	return fmt.Sprintf("docs-style: %s:%d: %s", i.Path, i.Line, i.Message)
}

type punctuationRule struct {
	char    string
	message string
}

var docStylePunctuationRules = []punctuationRule{
	{char: "\u2014", message: "replace em dash with comma, period, or parentheses"},
	{char: "\u2013", message: "replace en dash with hyphen, comma, or \"to\""},
	{char: "\u201c", message: "replace curly double quote with ASCII double quote (\")"},
	{char: "\u201d", message: "replace curly double quote with ASCII double quote (\")"},
	{char: "\u2018", message: "replace curly single quote with ASCII apostrophe (')"},
	{char: "\u2019", message: "replace curly single quote with ASCII apostrophe (')"},
	{char: "\u2026", message: "replace ellipsis character with three periods or rewrite"},
	{char: "\u00a0", message: "replace non-breaking space with a regular space"},
}

type phraseRule struct {
	label   string
	pattern *regexp.Regexp
}

var docStylePhraseRules = []phraseRule{
	{label: "at its core", pattern: regexp.MustCompile(`(?i)\bat its core\b`)},
	{label: "game-changer", pattern: regexp.MustCompile(`(?i)\bgame-changer\b`)},
	{label: "best-in-class", pattern: regexp.MustCompile(`(?i)\bbest-in-class\b`)},
	{label: "cutting-edge", pattern: regexp.MustCompile(`(?i)\bcutting-edge\b`)},
	{label: "world-class", pattern: regexp.MustCompile(`(?i)\bworld-class\b`)},
	{label: "state-of-the-art", pattern: regexp.MustCompile(`(?i)\bstate-of-the-art\b`)},
	{label: "seamlessly", pattern: regexp.MustCompile(`(?i)\bseamlessly\b`)},
	{label: "it is worth noting", pattern: regexp.MustCompile(`(?i)\bit is worth noting\b`)},
	{label: "delve into", pattern: regexp.MustCompile(`(?i)\bdelve into\b`)},
	{label: "in today's fast-paced", pattern: regexp.MustCompile(`(?i)\bin today's fast-paced\b`)},
	{label: "ever-evolving", pattern: regexp.MustCompile(`(?i)\bever-evolving\b`)},
	{label: "that being said", pattern: regexp.MustCompile(`(?i)\bthat being said\b`)},
	{label: "when it comes to", pattern: regexp.MustCompile(`(?i)\bwhen it comes to\b`)},
	{label: "plays a key role", pattern: regexp.MustCompile(`(?i)\bplays a key role\b`)},
	{label: "highlights the importance of", pattern: regexp.MustCompile(`(?i)\bhighlights the importance of\b`)},
	{label: "a testament to", pattern: regexp.MustCompile(`(?i)\ba testament to\b`)},
	{label: "in the realm of", pattern: regexp.MustCompile(`(?i)\bin the realm of\b`)},
	{label: "a powerful tool", pattern: regexp.MustCompile(`(?i)\ba powerful tool\b`)},
	{label: "paradigm shift", pattern: regexp.MustCompile(`(?i)\bparadigm shift\b`)},
	{label: "actionable insights", pattern: regexp.MustCompile(`(?i)\bactionable insights\b`)},
	{label: "deep dive", pattern: regexp.MustCompile(`(?i)\bdeep dive\b`)},
	{label: "north star", pattern: regexp.MustCompile(`(?i)\bnorth star\b`)},
	{label: "move the needle", pattern: regexp.MustCompile(`(?i)\bmove the needle\b`)},
	{label: "low-hanging fruit", pattern: regexp.MustCompile(`(?i)\blow-hanging fruit\b`)},
	{label: "circle back", pattern: regexp.MustCompile(`(?i)\bcircle back\b`)},
	{label: "synergy", pattern: regexp.MustCompile(`(?i)\bsynergy\b`)},
	{label: "holistic", pattern: regexp.MustCompile(`(?i)\bholistic\b`)},
	{label: "not X, it's Y construction", pattern: regexp.MustCompile(`(?i)\b(?:it'?s|this is)\s+not\s+(?:just\s+)?[^.,;\n]{1,60},\s*it'?s\b`)},
}

// isCustomMarkdownFile returns true for custom repository Markdown files checked
// by documentation style rules, skipping Microsoft boilerplate and generated docs/.
func isCustomMarkdownFile(relPath string) bool {
	norm := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
	switch norm {
	case "README.md", "REVIEW.md", "SUPPORT.md":
		return true
	case "LICENSE", "CONTRIBUTING.md", "SECURITY.md", "CODE_OF_CONDUCT.md":
		return false
	}
	if strings.HasPrefix(norm, "docs/") {
		return false
	}
	if !strings.HasSuffix(strings.ToLower(norm), ".md") {
		return false
	}
	return strings.HasPrefix(norm, ".github/") || strings.HasPrefix(norm, "spec/")
}

// isGeneratedDocsMarkdownFile returns true for generated tfplugindocs Markdown
// files under docs/, which are scanned for smart punctuation only.
func isGeneratedDocsMarkdownFile(relPath string) bool {
	norm := strings.TrimPrefix(filepath.ToSlash(relPath), "./")
	return strings.HasPrefix(norm, "docs/") && strings.HasSuffix(strings.ToLower(norm), ".md")
}

func collectCustomMarkdownFiles(repoRoot string) ([]string, error) {
	var files []string

	for _, name := range []string{"README.md", "REVIEW.md", "SUPPORT.md"} {
		if fileExists(filepath.Join(repoRoot, name)) {
			files = append(files, name)
		}
	}

	for _, dir := range []string{".github", "spec"} {
		found, err := walkMarkdownFiles(repoRoot, dir, isCustomMarkdownFile)
		if err != nil {
			return nil, err
		}
		files = append(files, found...)
	}

	sort.Strings(files)
	return files, nil
}

func collectGeneratedDocsMarkdownFiles(repoRoot string) ([]string, error) {
	files, err := walkMarkdownFiles(repoRoot, "docs", isGeneratedDocsMarkdownFile)
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func walkMarkdownFiles(repoRoot, subDir string, match func(string) bool) ([]string, error) {
	root := filepath.Join(repoRoot, subDir)
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, p)
		if err != nil {
			return err
		}
		norm := filepath.ToSlash(rel)
		if match(norm) {
			files = append(files, norm)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// checkDocStyle checks custom repository Markdown files against full punctuation
// and phrase rules, and scans generated docs/**/*.md files for smart punctuation
// only so Go MarkdownDescription strings cannot introduce smart typography.
func checkDocStyle(repoRoot string) ([]docStyleIssue, error) {
	customFiles, err := collectCustomMarkdownFiles(repoRoot)
	if err != nil {
		return nil, err
	}
	generatedFiles, err := collectGeneratedDocsMarkdownFiles(repoRoot)
	if err != nil {
		return nil, err
	}
	allFiles := make([]string, 0, len(customFiles)+len(generatedFiles))
	allFiles = append(allFiles, customFiles...)
	allFiles = append(allFiles, generatedFiles...)
	return checkDocStyleFiles(repoRoot, allFiles)
}

func checkDocStyleFiles(repoRoot string, relPaths []string) ([]docStyleIssue, error) {
	var issues []docStyleIssue
	for _, rel := range relPaths {
		norm := strings.TrimPrefix(filepath.ToSlash(rel), "./")
		var checkPhrases bool
		switch {
		case isCustomMarkdownFile(norm):
			checkPhrases = true
		case isGeneratedDocsMarkdownFile(norm):
			checkPhrases = false
		default:
			continue
		}
		raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(norm)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", norm, err)
		}
		issues = append(issues, checkDocStyleContentWithRules(norm, string(raw), checkPhrases)...)
	}
	return issues, nil
}

func checkDocStyleContent(relPath, content string) []docStyleIssue {
	return checkDocStyleContentWithRules(relPath, content, true)
}

func checkDocStyleContentWithRules(relPath, content string, checkPhrases bool) []docStyleIssue {
	var issues []docStyleIssue
	lines := strings.Split(content, "\n")

	inFence := false
	fenceChar := byte(0)
	fenceLen := 0

	for idx, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(line, " \t")

		if ch, n := parseFencePrefix(trimmed); n >= 3 {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = n
				continue
			}
			if ch == fenceChar && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				continue
			}
		}

		if inFence {
			continue
		}

		lineNum := idx + 1
		reportedPunct := make(map[string]bool)
		for _, rule := range docStylePunctuationRules {
			if strings.Contains(line, rule.char) && !reportedPunct[rule.message] {
				reportedPunct[rule.message] = true
				issues = append(issues, docStyleIssue{
					Path:    relPath,
					Line:    lineNum,
					Message: rule.message,
				})
			}
		}

		if checkPhrases {
			for _, rule := range docStylePhraseRules {
				if rule.pattern.MatchString(line) {
					issues = append(issues, docStyleIssue{
						Path:    relPath,
						Line:    lineNum,
						Message: fmt.Sprintf("avoid promotional or filler phrase %q; use plain technical language", rule.label),
					})
				}
			}
		}
	}

	return issues
}

func parseFencePrefix(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return ch, n
}
