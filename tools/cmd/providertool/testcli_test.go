// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"testing"
)

func TestParseShard(t *testing.T) {
	for _, s := range []string{"1/1", "2/3"} {
		if _, _, err := parseShard(s); err != nil {
			t.Errorf("parseShard(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"", "1", "0/2", "3/2", "a/2", "1/0"} {
		if _, _, err := parseShard(s); err == nil {
			t.Errorf("parseShard(%q) = nil, want error", s)
		}
	}
}

func TestShardPackages_BalancesByWeightAndCoversEachPackageOnce(t *testing.T) {
	pkgs := []string{"m/a", "m/b", "m/c", "m/d", "m/e"}
	weights := map[string]int64{"m/a": 90, "m/b": 50, "m/c": 40, "m/d": 30, "m/e": 0}

	first := shardPackages(pkgs, weights, 1, 2)
	second := shardPackages(pkgs, weights, 2, 2)

	if want := []string{"m/a", "m/d"}; !slices.Equal(first, want) {
		t.Errorf("shard 1/2 = %v, want %v", first, want)
	}
	if want := []string{"m/b", "m/c", "m/e"}; !slices.Equal(second, want) {
		t.Errorf("shard 2/2 = %v, want %v", second, want)
	}
	if all := shardPackages(pkgs, weights, 1, 1); !slices.Equal(all, pkgs) {
		t.Errorf("shard 1/1 = %v, want every package", all)
	}
}
