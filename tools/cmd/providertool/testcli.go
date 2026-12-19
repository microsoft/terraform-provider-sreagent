// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// runTestCLICmd runs the tests of packages that drive the Terraform CLI. CI
// splits them across parallel jobs with -shard and runs every other check in
// one job with check -skip-cli-tests.
func runTestCLICmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("test-cli", flag.ContinueOnError)
	shard := fs.String("shard", "1/1", "Run shard k of n (k/n); packages are balanced by test file size")
	race := fs.Bool("race", false, "Enable the Go race detector")
	nocache := fs.Bool("nocache", os.Getenv("CI") == "true", "Bypass the Go test result cache with -count=1 (default true when CI=true)")
	parallel := fs.Int("p", 4, "Number of test packages to run in parallel (go test -p); 0 uses the Go default")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	k, n, err := parseShard(*shard)
	if err != nil {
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

	pkgs, err := listGoPackages(ctx, repoRoot)
	if err != nil {
		return err
	}
	_, cli := splitTerraformCLIPackages(pkgs)
	weights := make(map[string]int64, len(pkgs))
	for _, p := range pkgs {
		weights[p.ImportPath] = testFileBytes(p)
	}
	selected := shardPackages(cli, weights, k, n)
	if len(selected) == 0 {
		fmt.Printf("shard %d/%d has no Terraform CLI-driven packages\n", k, n)
		return nil
	}
	fmt.Printf("shard %d/%d: %d of %d Terraform CLI-driven package(s)\n", k, n, len(selected), len(cli))

	testArgs := goTestOptions{nocache: *nocache, parallel: *parallel}.baseArgs()
	if *race {
		testArgs = append(testArgs, "-race")
	}
	return runTo(ctx, os.Stdout, repoRoot, "go", append(testArgs, selected...)...)
}

func parseShard(s string) (k, n int, err error) {
	ks, ns, ok := strings.Cut(s, "/")
	if ok {
		k, err = strconv.Atoi(ks)
		if err == nil {
			n, err = strconv.Atoi(ns)
		}
	}
	if !ok || err != nil || n < 1 || k < 1 || k > n {
		return 0, 0, fmt.Errorf("invalid -shard %q: want k/n with 1 <= k <= n", s)
	}
	return k, n, nil
}

// testFileBytes approximates a package's test cost by the size of its non-
// acceptance test files.
func testFileBytes(p goListPackage) int64 {
	var total int64
	for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
		if strings.HasSuffix(name, "_acc_test.go") {
			continue
		}
		if info, err := os.Stat(filepath.Join(p.Dir, name)); err == nil {
			total += info.Size()
		}
	}
	return total
}

// shardPackages assigns packages to n shards by placing the heaviest remaining
// package on the lightest shard, and returns shard k's packages sorted by path.
// The assignment depends only on its inputs, so every job sees the same split.
func shardPackages(pkgs []string, weights map[string]int64, k, n int) []string {
	order := slices.Clone(pkgs)
	slices.SortFunc(order, func(a, b string) int {
		if weights[a] != weights[b] {
			if weights[a] > weights[b] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	loads := make([]int64, n)
	var selected []string
	for _, p := range order {
		lightest := 0
		for i := 1; i < n; i++ {
			if loads[i] < loads[lightest] {
				lightest = i
			}
		}
		loads[lightest] += max(weights[p], 1)
		if lightest == k-1 {
			selected = append(selected, p)
		}
	}
	slices.Sort(selected)
	return selected
}
