// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestSplitTerraformCLIPackages(t *testing.T) {
	pkgs := []goListPackage{
		{ImportPath: "m/client", TestImports: []string{"net/http/httptest"}},
		{ImportPath: "m/contract", Deps: []string{"fmt", terraformTestingResourcePkg}},
		{ImportPath: "m/services/a", TestImports: []string{"m/contract"}},
		{ImportPath: "m/services/b", XTestImports: []string{terraformTestingResourcePkg}},
		{ImportPath: "m/config"},
	}

	other, cli := splitTerraformCLIPackages(pkgs)

	if want := []string{"m/client", "m/contract", "m/config"}; !slices.Equal(other, want) {
		t.Errorf("other = %v, want %v", other, want)
	}
	if want := []string{"m/services/a", "m/services/b"}; !slices.Equal(cli, want) {
		t.Errorf("cli = %v, want %v", cli, want)
	}
}

func TestRunCheckSteps_ParallelGroupKeepsOrderAndJoinsErrors(t *testing.T) {
	release := make(chan struct{})
	var ran []string
	steps := []checkStep{
		{name: "first", fn: func(w io.Writer) error {
			ran = append(ran, "first")
			_, err := fmt.Fprintln(w, "first output")
			return err
		}},
		{name: "slow", parallel: true, fn: func(w io.Writer) error {
			<-release
			_, _ = fmt.Fprintln(w, "slow output")
			return errors.New("slow failed")
		}},
		{name: "fast", parallel: true, fn: func(w io.Writer) error {
			close(release)
			_, _ = fmt.Fprintln(w, "fast output")
			return errors.New("fast failed")
		}},
		{name: "after", fn: func(io.Writer) error {
			ran = append(ran, "after")
			return nil
		}},
	}

	var out bytes.Buffer
	err := runCheckSteps(&out, steps)

	if err == nil || !strings.Contains(err.Error(), "slow: slow failed") || !strings.Contains(err.Error(), "fast: fast failed") {
		t.Fatalf("expected joined errors from both parallel steps, got %v", err)
	}
	if !slices.Equal(ran, []string{"first"}) {
		t.Errorf("steps after a failing group must not run, ran = %v", ran)
	}
	got := out.String()
	order := []string{"==> first", "first output", "==> slow", "slow output", "FAILED", "==> fast", "fast output"}
	pos := 0
	for _, s := range order {
		idx := strings.Index(got[pos:], s)
		if idx < 0 {
			t.Fatalf("output missing %q in declaration order:\n%s", s, got)
		}
		pos += idx + len(s)
	}
}
