// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// terraformTestingResourcePkg is the terraform-plugin-testing package whose
// UnitTest and Test helpers drive the Terraform CLI.
const terraformTestingResourcePkg = "github.com/hashicorp/terraform-plugin-testing/helper/resource"

// checkStep is one verification gate step. Consecutive parallel steps run
// concurrently with buffered output; fullOnly steps are skipped by -quick.
// static steps run in every mode, and docs steps also run in -docs mode.
type checkStep struct {
	name     string
	parallel bool
	fullOnly bool
	static   bool
	docs     bool
	fn       func(w io.Writer) error
}

func filterCheckSteps(steps []checkStep, keep func(checkStep) bool) []checkStep {
	var kept []checkStep
	for _, step := range steps {
		if keep(step) {
			kept = append(kept, step)
		}
	}
	return kept
}

// runCheckSteps runs steps in order and stops at the first failing group.
func runCheckSteps(out io.Writer, steps []checkStep) error {
	for i := 0; i < len(steps); {
		j := i + 1
		for steps[i].parallel && j < len(steps) && steps[j].parallel {
			j++
		}
		if err := runCheckStepGroup(out, steps[i:j]); err != nil {
			return err
		}
		i = j
	}
	return nil
}

func runCheckStepGroup(out io.Writer, group []checkStep) error {
	if len(group) == 1 {
		step := group[0]
		_, _ = fmt.Fprintf(out, "==> %s\n", step.name)
		start := time.Now()
		err := step.fn(out)
		printStepResult(out, err, time.Since(start))
		if err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
		return nil
	}

	type result struct {
		buf     bytes.Buffer
		err     error
		elapsed time.Duration
		done    chan struct{}
	}
	results := make([]*result, len(group))
	for k, step := range group {
		r := &result{done: make(chan struct{})}
		results[k] = r
		go func() {
			defer close(r.done)
			start := time.Now()
			r.err = step.fn(&r.buf)
			r.elapsed = time.Since(start)
		}()
	}

	// Print each step's buffered output in declaration order as soon as it and
	// every earlier step have finished, so concurrent logs never interleave.
	var errs []error
	for k, step := range group {
		r := results[k]
		<-r.done
		_, _ = fmt.Fprintf(out, "==> %s\n", step.name)
		_, _ = out.Write(r.buf.Bytes())
		printStepResult(out, r.err, r.elapsed)
		if r.err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", step.name, r.err))
		}
	}
	return errors.Join(errs...)
}

func printStepResult(out io.Writer, err error, elapsed time.Duration) {
	status := "ok"
	if err != nil {
		status = "FAILED"
	}
	_, _ = fmt.Fprintf(out, "    %s (%s)\n", status, elapsed.Round(100*time.Millisecond))
}

// runTo runs a command with combined output written to w. Stderr stays on
// os.Stderr when w is os.Stdout.
func runTo(ctx context.Context, w io.Writer, dir, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Stdout = w
	cmd.Stderr = w
	if f, ok := w.(*os.File); ok && f == os.Stdout {
		cmd.Stderr = os.Stderr
	}
	return cmd.Run()
}

type goTestOptions struct {
	race     bool
	raceAll  bool
	nocache  bool
	quick    bool
	skipCLI  bool
	parallel int
}

func (o goTestOptions) baseArgs() []string {
	args := []string{"test"}
	if o.nocache {
		args = append(args, "-count=1")
	}
	if o.parallel > 0 {
		args = append(args, "-p", strconv.Itoa(o.parallel))
	}
	return args
}

// runGoTests runs root and tools/ tests. -race covers packages whose tests do
// not drive the Terraform CLI; -race-all also covers CLI-driven packages.
// -quick and -skip-cli-tests skip CLI-driven packages entirely.
func runGoTests(ctx context.Context, w io.Writer, repoRoot, toolsDir string, o goTestOptions) error {
	base := o.baseArgs()
	race := o.race || o.raceAll
	withRace := func(args []string) []string {
		args = slices.Clone(args)
		if race {
			return append(args, "-race")
		}
		return args
	}
	skipCLI := o.quick || o.skipCLI

	if !skipCLI && (o.raceAll || !race) {
		if err := runTo(ctx, w, repoRoot, "go", append(withRace(base), "./...")...); err != nil {
			return err
		}
	} else {
		pkgs, err := listGoPackages(ctx, repoRoot)
		if err != nil {
			return err
		}
		other, cli := splitTerraformCLIPackages(pkgs)
		if len(other) > 0 {
			if err := runTo(ctx, w, repoRoot, "go", append(withRace(base), other...)...); err != nil {
				return err
			}
		}
		switch {
		case o.quick:
			_, _ = fmt.Fprintf(w, "  skipped %d Terraform CLI-driven package(s); run the full check to test them\n", len(cli))
		case o.skipCLI:
			_, _ = fmt.Fprintf(w, "  skipped %d Terraform CLI-driven package(s); run 'providertool test-cli' to test them\n", len(cli))
		case len(cli) > 0:
			if err := runTo(ctx, w, repoRoot, "go", append(slices.Clone(base), cli...)...); err != nil {
				return err
			}
		}
	}

	return runTo(ctx, w, toolsDir, "go", append(withRace(base), "./...")...)
}

type goListPackage struct {
	ImportPath   string   `json:"ImportPath"`
	Dir          string   `json:"Dir"`
	Deps         []string `json:"Deps"`
	TestGoFiles  []string `json:"TestGoFiles"`
	XTestGoFiles []string `json:"XTestGoFiles"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

func listGoPackages(ctx context.Context, dir string) ([]goListPackage, error) {
	stdout, stderr, err := runCapturedStdout(ctx, dir, nil, "go", "list", "-json=ImportPath,Dir,Deps,TestGoFiles,XTestGoFiles,TestImports,XTestImports", "./...")
	if err != nil {
		return nil, fmt.Errorf("go list ./...: %w: %s", err, strings.TrimSpace(stderr))
	}
	dec := json.NewDecoder(strings.NewReader(stdout))
	var pkgs []goListPackage
	for {
		var p goListPackage
		if err := dec.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				return pkgs, nil
			}
			return nil, fmt.Errorf("parsing go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

// splitTerraformCLIPackages separates packages whose tests import
// terraform-plugin-testing's resource helpers, directly or through a module
// helper package, from packages whose tests stay in-process.
func splitTerraformCLIPackages(pkgs []goListPackage) (other, cli []string) {
	drivers := map[string]bool{terraformTestingResourcePkg: true}
	for _, p := range pkgs {
		if slices.Contains(p.Deps, terraformTestingResourcePkg) {
			drivers[p.ImportPath] = true
		}
	}
	for _, p := range pkgs {
		drivesCLI := false
		for _, imp := range slices.Concat(p.TestImports, p.XTestImports) {
			if drivers[imp] {
				drivesCLI = true
				break
			}
		}
		if drivesCLI {
			cli = append(cli, p.ImportPath)
		} else {
			other = append(other, p.ImportPath)
		}
	}
	return other, cli
}
