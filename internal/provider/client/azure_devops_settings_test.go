// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestUnit_AzureDevOpsSettings_RequiresEverySwitch(t *testing.T) {
	t.Parallel()

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		for _, body := range []string{
			`null`, `{}`,
			`{"code":false,"workItems":true,"pipelines":true,"search":true,"testPlans":false}`,
			`{"code":true,"workItems":null,"pipelines":false,"search":true,"testPlans":false,"wiki":true}`,
		} {
			if _, err := decodeAzureDevOpsSettings([]byte(body), method); err == nil {
				t.Errorf("%s accepted incomplete settings: %s", method, body)
			}
		}
	}
}

func TestUnit_AzureDevOpsSettings_RejectsUnsafeWrites(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, key string
		value     any
	}{
		{"disabled", "wiki", false},
		{"external", "sourcePluginInstallation", "managed"},
		{"incomplete", "code", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s", r.Method)
				}
				body := map[string]any{"code": true, "workItems": true, "pipelines": true, "search": true, "testPlans": true, "wiki": true}
				body[tc.key] = tc.value
				_ = json.NewEncoder(w).Encode(body)
			})
			settings := DefaultAzureDevOpsSettings()
			_, err := c.CreateAzureDevOpsSettings(t.Context(), settings)
			if tc.name == "disabled" {
				if !IsAlreadyExists(err) {
					t.Fatalf("expected import requirement, got %v", err)
				}
				return
			}
			if err == nil || IsAlreadyExists(err) {
				t.Fatalf("unexpected adoption result: %v", err)
			}
			if _, err := c.UpdateAzureDevOpsSettings(t.Context(), settings); err == nil || (tc.name == "external" && !strings.Contains(err.Error(), "externally managed")) {
				t.Fatalf("unexpected reset result: %v", err)
			}
		})
	}
}
