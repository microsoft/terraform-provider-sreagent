// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var exampleModuleFileRe = regexp.MustCompile(`file\("\$\{path\.module\}/([^"]+)"\)`)

func runCheckCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fix := fs.Bool("fix", false, "Apply automatic formatting fixes and accept regenerated docs")
	race := fs.Bool("race", false, "Enable the Go race detector for packages whose tests do not drive the Terraform CLI")
	raceAll := fs.Bool("race-all", false, "Enable the Go race detector for every package, including Terraform CLI-driven tests")
	deps := fs.Bool("deps", false, "Run govulncheck and inspect direct dependency updates")
	quick := fs.Bool("quick", false, "Run the fast inner-loop subset concurrently (static checks, build, vet, lint, and cached tests that do not drive the Terraform CLI)")
	nocache := fs.Bool("nocache", os.Getenv("CI") == "true", "Bypass the Go test result cache with -count=1 (default true when CI=true)")
	parallel := fs.Int("p", 4, "Number of test packages to run in parallel (go test -p); 0 uses the Go default")
	skipCLI := fs.Bool("skip-cli-tests", false, "Skip tests of packages that drive the Terraform CLI (CI runs them with 'providertool test-cli -shard k/n')")
	docsOnly := fs.Bool("docs", false, "Run only the static checks and the docs and example checks (terraform fmt, tfplugindocs drift, terraform validate), for changes limited to docs/, templates/, and examples/")
	staticOnly := fs.Bool("static", false, "Run only the static text checks (LICENSE, public hygiene, documentation style, spec TODOs), for Markdown and text-only changes")
	if err := fs.Parse(args); err != nil {
		return err
	}
	modes := 0
	for _, on := range []bool{*quick, *docsOnly, *staticOnly} {
		if on {
			modes++
		}
	}
	if modes > 1 {
		return errors.New("-quick, -docs, and -static are mutually exclusive")
	}
	if modes > 0 && *deps {
		return errors.New("-deps cannot be combined with -quick, -docs, or -static")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	toolsDir := filepath.Join(repoRoot, "tools")

	// The docs, example validation, and schema compatibility steps share one
	// provider build and one `terraform providers schema -json` dump.
	build := newProviderBuild(ctx, repoRoot)
	defer build.cleanup()

	testOpts := goTestOptions{
		race:     *race,
		raceAll:  *raceAll,
		nocache:  *nocache,
		parallel: *parallel,
		quick:    *quick,
		skipCLI:  *skipCLI,
	}

	steps := []checkStep{
		{
			name:   "Checking required tools",
			static: true,
			fn: func(io.Writer) error {
				required := []string{"go", "terraform", "golangci-lint"}
				switch {
				case *quick:
					required = []string{"go", "golangci-lint"}
				case *docsOnly:
					required = []string{"go", "terraform"}
				case *staticOnly:
					required = []string{"go"}
				}
				for _, tool := range required {
					if _, err := exec.LookPath(tool); err != nil {
						return fmt.Errorf("required tool %q was not found on PATH", tool)
					}
				}
				return nil
			},
		},
		{
			name: "Checking gofmt (root and tools/)",
			// gofmt -w rewrites files, so -fix runs it alone before concurrent steps read sources.
			parallel: !*fix,
			fn: func(w io.Writer) error {
				if *fix {
					if err := runTo(ctx, w, repoRoot, "gofmt", "-s", "-w", "."); err != nil {
						return err
					}
				}
				out, err := runCaptured(ctx, repoRoot, nil, "gofmt", "-s", "-l", ".")
				if err != nil {
					return err
				}
				var unformatted []string
				for _, line := range strings.Split(out, "\n") {
					if trimmed := strings.TrimSpace(line); trimmed != "" {
						unformatted = append(unformatted, filepath.ToSlash(trimmed))
					}
				}
				if len(unformatted) > 0 {
					for _, f := range unformatted {
						_, _ = fmt.Fprintf(w, "  unformatted: %s\n", f)
					}
					return errors.New("run 'gofmt -s -w .' or 'go run -C tools ./cmd/providertool check -fix' to fix formatting")
				}
				return nil
			},
		},
		{
			name:     "Checking MIT SPDX headers on all .go files",
			parallel: true,
			fn: func(w io.Writer) error {
				missing, err := checkAllGoHeaders(repoRoot)
				if err != nil {
					return err
				}
				if len(missing) > 0 {
					for _, f := range missing {
						_, _ = fmt.Fprintf(w, "  missing/invalid header: %s\n", f)
					}
					return errors.New("one or more .go files are missing the required MIT SPDX header")
				}
				return nil
			},
		},
		{
			name:     "Checking LICENSE file for MIT detection",
			parallel: true,
			static:   true,
			fn: func(io.Writer) error {
				return checkLicenseFile(repoRoot)
			},
		},
		{
			name:     "Checking .goreleaser.yml checksum artifact filtering",
			parallel: true,
			fn: func(io.Writer) error {
				return checkGoReleaserChecksumConfig(repoRoot)
			},
		},
		{
			name:     "Checking public repository hygiene",
			parallel: true,
			static:   true,
			fn: func(w io.Writer) error {
				findings, err := checkPublicHygiene(repoRoot)
				if err != nil {
					return err
				}
				if len(findings) > 0 {
					for _, f := range findings {
						_, _ = fmt.Fprintf(w, "  %s\n", f)
					}
					return fmt.Errorf("found %d public-hygiene issue(s)", len(findings))
				}
				return nil
			},
		},
		{
			name:     "Checking documentation style",
			parallel: true,
			static:   true,
			fn: func(w io.Writer) error {
				issues, err := checkDocStyle(repoRoot)
				if err != nil {
					return err
				}
				if len(issues) > 0 {
					for _, iss := range issues {
						_, _ = fmt.Fprintf(w, "  %s\n", iss.String())
					}
					return fmt.Errorf("found %d documentation style issue(s)", len(issues))
				}
				return nil
			},
		},
		{
			name:     "Checking changelog fragments in .changes/unreleased",
			parallel: true,
			static:   true,
			fn: func(w io.Writer) error {
				problems, err := checkChangeFragments(repoRoot)
				if err != nil {
					return err
				}
				if len(problems) > 0 {
					for _, p := range problems {
						_, _ = fmt.Fprintf(w, "  %s\n", p)
					}
					return fmt.Errorf("found %d invalid changelog fragment(s)", len(problems))
				}
				return nil
			},
		},
		{
			name:     "Checking spec/resources for unresolved TODOs",
			parallel: true,
			static:   true,
			fn: func(w io.Writer) error {
				todos, err := checkSpecTODOs(repoRoot)
				if err != nil {
					return err
				}
				if len(todos) > 0 {
					for _, t := range todos {
						_, _ = fmt.Fprintf(w, "  %s\n", t)
					}
					return fmt.Errorf("found %d unresolved TODO marker(s) in spec/resources/", len(todos))
				}
				return nil
			},
		},
		{
			name:     "Checking go.mod for local replace directives (root and tools/)",
			parallel: true,
			fn: func(w io.Writer) error {
				violations, err := checkGoModLocalReplaces(repoRoot)
				if err != nil {
					return err
				}
				if len(violations) > 0 {
					for _, v := range violations {
						_, _ = fmt.Fprintf(w, "  %s\n", v)
					}
					return errors.New("remove local filesystem replace directives from go.mod before committing")
				}
				return nil
			},
		},
		{
			name:     "Checking go.mod tidy (root and tools/)",
			parallel: true,
			fn: func(w io.Writer) error {
				if err := runTo(ctx, w, repoRoot, "go", "mod", "tidy", "-diff"); err != nil {
					return fmt.Errorf("root go.mod is not tidy: %w", err)
				}
				if err := runTo(ctx, w, toolsDir, "go", "mod", "tidy", "-diff"); err != nil {
					return fmt.Errorf("tools/go.mod is not tidy: %w", err)
				}
				return nil
			},
		},
		{
			name:     "Running go build ./... (root and tools/)",
			parallel: *quick,
			fn: func(w io.Writer) error {
				if err := runTo(ctx, w, repoRoot, "go", "build", "./..."); err != nil {
					return err
				}
				return runTo(ctx, w, toolsDir, "go", "build", "./...")
			},
		},
		{
			name:     "Running go vet ./... (root and tools/)",
			parallel: *quick,
			fn: func(w io.Writer) error {
				if err := runTo(ctx, w, repoRoot, "go", "vet", "./..."); err != nil {
					return err
				}
				return runTo(ctx, w, toolsDir, "go", "vet", "./...")
			},
		},
		{
			name:     "Running golangci-lint run (root and tools/)",
			parallel: *quick,
			fn: func(w io.Writer) error {
				if err := runTo(ctx, w, repoRoot, "golangci-lint", "run"); err != nil {
					return err
				}
				cfgPath := filepath.Join(repoRoot, ".golangci.yml")
				return runTo(ctx, w, toolsDir, "golangci-lint", "run", "--config", cfgPath)
			},
		},
		{
			name:     "Running go test (root and tools/)",
			parallel: *quick,
			fn: func(w io.Writer) error {
				return runGoTests(ctx, w, repoRoot, toolsDir, testOpts)
			},
		},
		{
			name:     "Checking Terraform example formatting",
			fullOnly: true,
			docs:     true,
			fn: func(w io.Writer) error {
				if *fix {
					if err := runTo(ctx, w, repoRoot, "terraform", "fmt", "-recursive", "examples/"); err != nil {
						return err
					}
				}
				return runTo(ctx, w, repoRoot, "terraform", "fmt", "-check", "-recursive", "examples/")
			},
		},
		{
			name:     "Generating and validating documentation (tfplugindocs)",
			fullOnly: true,
			docs:     true,
			fn: func(io.Writer) error {
				return checkAndValidateDocs(ctx, repoRoot, toolsDir, build, *fix)
			},
		},
		{
			name:     "Validating Terraform examples against built provider binary",
			fullOnly: true,
			docs:     true,
			fn: func(io.Writer) error {
				return validateExamples(ctx, repoRoot, build)
			},
		},
		{
			name:     "Checking schema compatibility with " + schemaBaselinePath,
			fullOnly: true,
			fn: func(w io.Writer) error {
				raw, err := build.providersSchemaJSON()
				if err != nil {
					return err
				}
				return checkSchemaCompatibility(w, repoRoot, raw)
			},
		},
	}

	if *deps {
		steps = append(steps, checkStep{
			name: "Checking vulnerabilities and direct dependency updates (root and tools/)",
			fn: func(io.Writer) error {
				return checkDependencies(ctx, repoRoot, toolsDir)
			},
		})
	}

	switch {
	case *quick:
		steps = filterCheckSteps(steps, func(s checkStep) bool { return !s.fullOnly })
	case *docsOnly:
		steps = filterCheckSteps(steps, func(s checkStep) bool { return s.static || s.docs })
	case *staticOnly:
		steps = filterCheckSteps(steps, func(s checkStep) bool { return s.static })
	}
	if err := runCheckSteps(os.Stdout, steps); err != nil {
		return err
	}

	fmt.Println("All checks passed.")
	return nil
}

func checkAndValidateDocs(ctx context.Context, repoRoot, toolsDir string, build *providerBuild, fix bool) error {
	docsDir := filepath.Join(repoRoot, "docs")
	beforeHashes, err := hashDirectory(repoRoot, docsDir)
	if err != nil {
		return err
	}

	// Passing the shared schema dump lets tfplugindocs skip its own provider
	// build and Terraform init. `go generate` in tools/ still works without it.
	schemaFile, err := build.tfplugindocsSchemaFile()
	if err != nil {
		return err
	}
	if err := runStreaming(ctx, toolsDir, "go", "run", "github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs", "generate", "--provider-dir", "..", "--provider-name", "sreagent", "--providers-schema", schemaFile); err != nil {
		return fmt.Errorf("tfplugindocs generate failed: %w", err)
	}
	if err := runStreaming(ctx, toolsDir, "go", "run", "github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs", "validate", "--provider-dir", "..", "--provider-name", "sreagent"); err != nil {
		return fmt.Errorf("tfplugindocs validate failed: %w", err)
	}

	generatedFiles, err := collectGeneratedDocsMarkdownFiles(repoRoot)
	if err != nil {
		return err
	}
	docIssues, err := checkDocStyleFiles(repoRoot, generatedFiles)
	if err != nil {
		return err
	}
	if len(docIssues) > 0 {
		for _, iss := range docIssues {
			fmt.Printf("  %s\n", iss.String())
		}
		return fmt.Errorf("found %d smart punctuation issue(s) in generated docs/", len(docIssues))
	}

	if os.Getenv("CI") == "true" {
		out, err := runCaptured(ctx, repoRoot, nil, "git", "status", "--porcelain", "docs/")
		if err != nil {
			return err
		}
		var drift []string
		for _, line := range strings.Split(out, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				drift = append(drift, trimmed)
			}
		}
		if len(drift) > 0 {
			for _, d := range drift {
				fmt.Printf("  doc drift: %s\n", d)
			}
			return errors.New("generated docs/ are out of date; commit the regenerated docs/")
		}
		return nil
	}

	if !fix {
		afterHashes, err := hashDirectory(repoRoot, docsDir)
		if err != nil {
			return err
		}
		changed := diffHashMaps(beforeHashes, afterHashes)
		if len(changed) > 0 {
			for _, f := range changed {
				fmt.Printf("  regenerated: %s\n", f)
			}
			return errors.New("generated docs/ changed during check; review and commit the updated docs/ (or rerun with -fix)")
		}
	}

	return nil
}

func hashDirectory(repoRoot, dir string) (map[string]string, error) {
	hashes := make(map[string]string)
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			return hashes, nil
		}
		return nil, err
	}

	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		rel, err := filepath.Rel(repoRoot, p)
		if err != nil {
			return err
		}
		hashes[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return hashes, err
}

func diffHashMaps(before, after map[string]string) []string {
	keys := make(map[string]struct{}, len(before)+len(after))
	for k := range before {
		keys[k] = struct{}{}
	}
	for k := range after {
		keys[k] = struct{}{}
	}

	var changed []string
	for k := range keys {
		if before[k] != after[k] {
			changed = append(changed, k)
		}
	}
	sort.Strings(changed)
	return changed
}

func validateExamples(ctx context.Context, repoRoot string, build *providerBuild) error {
	env, tempDir, err := build.terraformEnv()
	if err != nil {
		return err
	}

	exampleDirs, err := findExampleDirs(filepath.Join(repoRoot, "examples"))
	if err != nil {
		return err
	}

	validateRoot := filepath.Join(tempDir, "validate")

	stageDirs := make([]string, len(exampleDirs))
	for i, dir := range exampleDirs {
		stageDir := filepath.Join(validateRoot, fmt.Sprintf("case-%d", i+1))
		if err := stageExampleDir(dir, stageDir); err != nil {
			return err
		}
		stageDirs[i] = stageDir
	}

	// Each terraform validate starts its own Terraform and provider process,
	// so a small worker pool keeps the step short without oversubscribing CPUs.
	type result struct {
		out string
		err error
	}
	results := make([]result, len(stageDirs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(len(stageDirs), max(1, runtime.NumCPU()/2), 8) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out, err := runCaptured(ctx, repoRoot, env, "terraform", "-chdir="+stageDirs[i], "validate", "-no-color")
				results[i] = result{out: out, err: err}
			}
		}()
	}
	for i := range stageDirs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	for i, r := range results {
		if r.err != nil {
			relDir, err := filepath.Rel(repoRoot, exampleDirs[i])
			if err != nil {
				relDir = exampleDirs[i]
			}
			fmt.Print(r.out)
			return fmt.Errorf("terraform validate failed for %s: %w", filepath.ToSlash(relDir), r.err)
		}
	}

	fmt.Printf("  validated %d example directories\n", len(exampleDirs))
	return nil
}

// stageExampleDir copies the .tf files from dir into stageDir, writes
// placeholder fixtures for file("${path.module}/...") references, and adds a
// required_providers block when the example does not declare one.
func stageExampleDir(dir, stageDir string) error {
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	hasRequiredProviders := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".tf") {
			continue
		}
		srcPath := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(stageDir, entry.Name()), raw, 0o600); err != nil {
			return err
		}
		content := string(raw)
		if strings.Contains(content, "required_providers") {
			hasRequiredProviders = true
		}
		for _, match := range exampleModuleFileRe.FindAllStringSubmatch(content, -1) {
			fixturePath := filepath.Join(stageDir, filepath.FromSlash(match[1]))
			if err := os.MkdirAll(filepath.Dir(fixturePath), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(fixturePath, []byte("# placeholder for terraform validate\n"), 0o600); err != nil {
				return err
			}
		}
	}

	if !hasRequiredProviders {
		providerTF := `terraform {
  required_providers {
    sreagent = {
      source = "microsoft/sreagent"
    }
  }
}
`
		if err := os.WriteFile(filepath.Join(stageDir, "_provider.tf"), []byte(providerTF), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func findExampleDirs(examplesRoot string) ([]string, error) {
	dirSet := make(map[string]struct{})
	err := filepath.WalkDir(examplesRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".tf") {
			dirSet[filepath.Dir(p)] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(dirSet))
	for d := range dirSet {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	return dirs, nil
}

type goListModule struct {
	Path     string `json:"Path"`
	Version  string `json:"Version"`
	Main     bool   `json:"Main"`
	Indirect bool   `json:"Indirect"`
	Update   *struct {
		Version string `json:"Version"`
	} `json:"Update"`
}

func checkDependencies(ctx context.Context, repoRoot, toolsDir string) error {
	var vulnErr error
	if _, err := exec.LookPath("govulncheck"); err != nil {
		msg := "govulncheck not found on PATH; install with 'go install golang.org/x/vuln/cmd/govulncheck@v1.11.0'"
		if os.Getenv("CI") == "true" {
			return errors.New(msg)
		}
		fmt.Printf("  warning: %s\n", msg)
	} else {
		fmt.Println("  running govulncheck (root)...")
		if err := runStreaming(ctx, repoRoot, "govulncheck", "./..."); err != nil {
			vulnErr = fmt.Errorf("root govulncheck failed: %w", err)
		}
		fmt.Println("  running govulncheck (tools/)...")
		if err := runStreaming(ctx, toolsDir, "govulncheck", "./..."); err != nil {
			if vulnErr != nil {
				vulnErr = fmt.Errorf("%w; tools govulncheck failed: %w", vulnErr, err)
			} else {
				vulnErr = fmt.Errorf("tools govulncheck failed: %w", err)
			}
		}
	}

	reportDirectUpdates(ctx, repoRoot, "root")
	reportDirectUpdates(ctx, toolsDir, "tools/")
	return vulnErr
}

func reportDirectUpdates(ctx context.Context, moduleDir, label string) {
	fmt.Printf("  checking direct module updates in %s (informational)...\n", label)
	out, _, err := runCapturedStdout(ctx, moduleDir, nil, "go", "list", "-m", "-u", "-json", "all")
	if err != nil {
		fmt.Printf("  note: skipped online dependency update check for %s (%v)\n", label, err)
		return
	}

	dec := json.NewDecoder(strings.NewReader(out))
	var direct []goListModule
	for {
		var m goListModule
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			fmt.Printf("  note: could not parse module list output for %s (%v)\n", label, err)
			return
		}
		if !m.Main && !m.Indirect {
			direct = append(direct, m)
		}
	}

	sort.Slice(direct, func(i, j int) bool {
		return direct[i].Path < direct[j].Path
	})

	updatesAvailable := 0
	for _, m := range direct {
		if m.Update != nil && m.Update.Version != "" && m.Update.Version != m.Version {
			updatesAvailable++
			fmt.Printf("  update available (%s): %s %s -> %s\n", label, m.Path, m.Version, m.Update.Version)
		} else {
			fmt.Printf("  up to date (%s):       %s %s\n", label, m.Path, m.Version)
		}
	}
	if updatesAvailable == 0 {
		fmt.Printf("  all direct dependencies in %s are at their latest minor/patch release\n", label)
	}
}

func checkLicenseFile(repoRoot string) error {
	licensePath := filepath.Join(repoRoot, "LICENSE")
	raw, err := os.ReadFile(licensePath)
	if err != nil {
		return fmt.Errorf("reading LICENSE: %w", err)
	}
	text := strings.TrimPrefix(string(raw), "\uFEFF")
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if line != "MIT License" {
			return fmt.Errorf("LICENSE must start with \"MIT License\" for GitHub and Terraform Registry detection (found %q)", line)
		}
		return nil
	}
	return errors.New("LICENSE file is empty")
}

func checkGoReleaserChecksumConfig(repoRoot string) error {
	cfgPath := filepath.Join(repoRoot, ".goreleaser.yml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("reading .goreleaser.yml: %w", err)
	}
	return validateGoReleaserChecksumConfig(string(raw))
}

func validateGoReleaserChecksumConfig(content string) error {
	var (
		section    string
		inCheckIDs bool
		idsIndent  int
		hasSBOMs   bool
		archiveIDs = make(map[string]struct{})
		sbomIDs    = make(map[string]struct{})
		checkIDs   []string
	)

	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = line[:idx]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 && strings.HasSuffix(trimmed, ":") {
			section = strings.TrimSuffix(trimmed, ":")
			inCheckIDs = false
			if section == "sboms" {
				hasSBOMs = true
			}
			continue
		}

		switch section {
		case "archives", "sboms":
			val := strings.TrimPrefix(trimmed, "- ")
			val = strings.TrimSpace(val)
			if id, ok := strings.CutPrefix(val, "id:"); ok {
				id = strings.Trim(strings.TrimSpace(id), `"'`)
				if id != "" {
					if section == "archives" {
						archiveIDs[id] = struct{}{}
					} else {
						sbomIDs[id] = struct{}{}
					}
				}
			}
		case "checksum":
			if inCheckIDs && indent <= idsIndent && !strings.HasPrefix(trimmed, "- ") {
				inCheckIDs = false
			}
			if rest, ok := strings.CutPrefix(trimmed, "ids:"); ok {
				rest = strings.TrimSpace(rest)
				if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
					inner := strings.TrimSpace(rest[1 : len(rest)-1])
					for _, part := range strings.Split(inner, ",") {
						if id := strings.Trim(strings.TrimSpace(part), `"'`); id != "" {
							checkIDs = append(checkIDs, id)
						}
					}
					inCheckIDs = false
				} else {
					inCheckIDs = true
					idsIndent = indent
				}
				continue
			}
			if inCheckIDs && strings.HasPrefix(trimmed, "- ") {
				if id := strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")), `"'`); id != "" {
					checkIDs = append(checkIDs, id)
				}
			}
		}
	}

	if !hasSBOMs {
		return nil
	}
	if len(sbomIDs) == 0 {
		sbomIDs["default"] = struct{}{}
	}
	if len(checkIDs) == 0 {
		return errors.New(".goreleaser.yml configures sboms: without checksum.ids; Terraform Registry rejects *_SHA256SUMS entries for *.sbom.json files")
	}
	for _, id := range checkIDs {
		if _, isSBOM := sbomIDs[id]; isSBOM {
			return fmt.Errorf(".goreleaser.yml checksum.ids includes SBOM id %q; exclude SBOMs from *_SHA256SUMS", id)
		}
		if _, isArchive := archiveIDs[id]; !isArchive {
			return fmt.Errorf(".goreleaser.yml checksum.ids references %q, which is not an explicit archives[].id", id)
		}
	}
	return nil
}

type hygieneRule struct {
	label   string
	pattern *regexp.Regexp
}

var publicHygieneRules = []hygieneRule{
	{
		label:   "private key block",
		pattern: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
	},
}

const privateDenylistEnv = "PROVIDERTOOL_DENYLIST"

// loadPrivateDenylistRules reads maintainer-only terms that must not appear in
// the public repository. Terms come from PROVIDERTOOL_DENYLIST (newline or
// comma separated) and from the untracked file .git/info/hygiene-denylist.
// Findings never print the matched term.
func loadPrivateDenylistRules(repoRoot string) []hygieneRule {
	var raw []string
	if v := os.Getenv(privateDenylistEnv); v != "" {
		raw = append(raw, strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == ',' })...)
	}
	if out, err := exec.Command("git", "-C", repoRoot, "rev-parse", "--git-path", "info/hygiene-denylist").Output(); err == nil {
		path := strings.TrimSpace(string(out))
		if !filepath.IsAbs(path) {
			path = filepath.Join(repoRoot, path)
		}
		if data, err := os.ReadFile(path); err == nil {
			raw = append(raw, strings.Split(string(data), "\n")...)
		}
	}
	return privateDenylistRules(raw)
}

func privateDenylistRules(terms []string) []hygieneRule {
	seen := make(map[string]struct{})
	var rules []hygieneRule
	for _, term := range terms {
		term = strings.TrimSpace(strings.TrimSuffix(term, "\r"))
		if term == "" || strings.HasPrefix(term, "#") {
			continue
		}
		key := strings.ToLower(term)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		rules = append(rules, hygieneRule{
			label:   "private denylist term",
			pattern: regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(term) + `\b`),
		})
	}
	return rules
}

func checkPublicHygiene(repoRoot string) ([]string, error) {
	rules := append(append([]hygieneRule{}, publicHygieneRules...), loadPrivateDenylistRules(repoRoot)...)
	var findings []string
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".terraform", "dist", "bin", "build", ".smoke-test", ".check-tmp", ".providertool-tmp":
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(repoRoot, p)
		if err != nil {
			return err
		}
		norm := filepath.ToSlash(rel)
		// Skip self-definition and unit tests that construct synthetic negative fixtures.
		if norm == "tools/cmd/providertool/check.go" || strings.HasSuffix(norm, "_test.go") {
			return nil
		}
		if !isScannableTextFile(norm) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		findings = append(findings, scanPublicHygieneContent(norm, string(raw), rules)...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(findings)
	return findings, nil
}

func isScannableTextFile(normPath string) bool {
	ext := strings.ToLower(filepath.Ext(normPath))
	switch ext {
	case ".go", ".md", ".tmpl", ".tf", ".yml", ".yaml", ".json", ".hcl", ".sh", ".ps1":
		return true
	}
	base := filepath.Base(normPath)
	return base == "LICENSE" || base == "CODEOWNERS" || base == "GNUmakefile"
}

func scanPublicHygieneContent(relPath, content string, rules []hygieneRule) []string {
	var findings []string
	for idx, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		for _, rule := range rules {
			if rule.pattern != nil && rule.pattern.MatchString(line) {
				findings = append(findings, fmt.Sprintf("%s:%d: disallowed %s", relPath, idx+1, rule.label))
			}
		}
	}
	return findings
}

func runStreaming(ctx context.Context, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func runCaptured(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func runCapturedStdout(ctx context.Context, dir string, env []string, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func checkSpecTODOs(repoRoot string) ([]string, error) {
	specDir := filepath.Join(repoRoot, "spec", "resources")
	entries, err := os.ReadDir(specDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)

	var findings []string
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(specDir, name))
		if err != nil {
			return nil, fmt.Errorf("reading spec/resources/%s: %w", name, err)
		}
		for idx, rawLine := range strings.Split(string(raw), "\n") {
			line := strings.TrimSuffix(rawLine, "\r")
			if strings.Contains(line, "TODO:") {
				findings = append(findings, fmt.Sprintf("spec/resources/%s:%d: unresolved TODO marker: %s", name, idx+1, strings.TrimSpace(line)))
			}
		}
	}
	return findings, nil
}

func checkGoModLocalReplaces(repoRoot string) ([]string, error) {
	var violations []string
	for _, rel := range []string{"go.mod", "tools/go.mod"} {
		absPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
		if !fileExists(absPath) {
			continue
		}
		found, err := checkGoModFileLocalReplaces(absPath, rel)
		if err != nil {
			return nil, err
		}
		violations = append(violations, found...)
	}
	return violations, nil
}

func checkGoModFileLocalReplaces(absPath, relPath string) ([]string, error) {
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", relPath, err)
	}
	return scanGoModLocalReplaces(relPath, string(raw)), nil
}

func scanGoModLocalReplaces(relPath, content string) []string {
	var violations []string
	inBlock := false

	checkSpec := func(lineNum int, spec string) {
		target, ok := parseGoModReplaceTarget(spec)
		if ok && isLocalGoModPath(target) {
			violations = append(violations, fmt.Sprintf("%s:%d: local replace directive points to %q", relPath, lineNum, target))
		}
	}

	for idx, rawLine := range strings.Split(content, "\n") {
		lineNum := idx + 1
		line := strings.TrimSpace(stripGoModComment(strings.TrimSuffix(rawLine, "\r")))
		if line == "" {
			continue
		}

		if inBlock {
			if closeIdx := strings.IndexByte(line, ')'); closeIdx >= 0 {
				before := strings.TrimSpace(line[:closeIdx])
				if before != "" {
					checkSpec(lineNum, before)
				}
				inBlock = false
				continue
			}
			checkSpec(lineNum, line)
			continue
		}

		if !strings.HasPrefix(line, "replace") {
			continue
		}
		rest := line[len("replace"):]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != '(' {
			continue
		}
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(rest, "(") {
			inside := strings.TrimSpace(rest[1:])
			if closeIdx := strings.IndexByte(inside, ')'); closeIdx >= 0 {
				before := strings.TrimSpace(inside[:closeIdx])
				if before != "" {
					checkSpec(lineNum, before)
				}
				continue
			}
			inBlock = true
			if inside != "" {
				checkSpec(lineNum, inside)
			}
			continue
		}
		checkSpec(lineNum, rest)
	}

	return violations
}

func stripGoModComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if quote == '"' && ch == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '`' {
			quote = ch
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return line[:i]
		}
	}
	return line
}

func parseGoModReplaceTarget(spec string) (string, bool) {
	_, rhs, ok := strings.Cut(spec, "=>")
	if !ok {
		return "", false
	}
	rhs = strings.TrimSpace(rhs)
	if rhs == "" {
		return "", false
	}

	if rhs[0] == '"' || rhs[0] == '`' {
		quote := rhs[0]
		end := 1
		for end < len(rhs) {
			if quote == '"' && rhs[end] == '\\' && end+1 < len(rhs) {
				end += 2
				continue
			}
			if rhs[end] == quote {
				token := rhs[:end+1]
				if unquoted, err := strconv.Unquote(token); err == nil {
					return unquoted, unquoted != ""
				}
				return rhs[1:end], end > 1
			}
			end++
		}
		return rhs[1:], len(rhs) > 1
	}

	fields := strings.Fields(rhs)
	if len(fields) == 0 {
		return "", false
	}
	return fields[0], true
}

func isLocalGoModPath(target string) bool {
	if target == "." || target == ".." {
		return true
	}
	for _, prefix := range []string{"./", "../", `.\\`, `..\\`, "/", `\`} {
		if strings.HasPrefix(target, prefix) {
			return true
		}
	}
	// Single-backslash relative prefixes .\ and ..\
	if strings.HasPrefix(target, `.\`) || strings.HasPrefix(target, `..\`) {
		return true
	}
	// Windows drive letter path such as C:\foo or C:/foo.
	if len(target) >= 2 && ((target[0] >= 'A' && target[0] <= 'Z') || (target[0] >= 'a' && target[0] <= 'z')) && target[1] == ':' {
		return true
	}
	return false
}
