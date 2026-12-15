// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	expectedCopyrightLine = "// Copyright Microsoft Corporation 2026"
	expectedSPDXLine      = "// SPDX-License-Identifier: MIT"
)

func checkGoFileHeader(absPath string) error {
	f, err := os.Open(absPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	var lines []string
	for len(lines) < 2 && scanner.Scan() {
		lines = append(lines, strings.TrimSuffix(scanner.Text(), "\r"))
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(lines) < 2 || lines[0] != expectedCopyrightLine || lines[1] != expectedSPDXLine {
		return fmt.Errorf("missing required MIT SPDX header (%q and %q)", expectedCopyrightLine, expectedSPDXLine)
	}
	return nil
}

func checkAllGoHeaders(repoRoot string) ([]string, error) {
	var missing []string
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".check-tmp" || name == ".terraform" || name == "dist" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if err := checkGoFileHeader(p); err != nil {
			rel, relErr := filepath.Rel(repoRoot, p)
			if relErr != nil {
				rel = p
			}
			missing = append(missing, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(missing)
	return missing, nil
}
