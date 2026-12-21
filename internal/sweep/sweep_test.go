// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package sweep_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/sweep"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

// mockAgent serves list, item GET, and DELETE routes for every swept collection.
type mockAgent struct {
	mu      sync.Mutex
	lists   map[string][]map[string]any
	deleted []string
}

func newMockAgent() *mockAgent {
	ext := func(names ...string) []map[string]any {
		var out []map[string]any
		for _, n := range names {
			out = append(out, map[string]any{"name": n, "type": "x", "properties": map[string]any{}})
		}
		return out
	}
	connectors := []map[string]any{
		{"name": "tfacc-kf-1", "type": "x", "properties": map[string]any{"dataConnectorType": "KnowledgeFile"}},
		{"name": "tfacc-kusto-connector", "type": "x", "properties": map[string]any{"dataConnectorType": "Kusto"}},
		{"name": "team-runbook", "type": "x", "properties": map[string]any{"dataConnectorType": "KnowledgeFile"}},
	}
	return &mockAgent{lists: map[string][]map[string]any{
		"/api/v2/extendedAgent/agents":               ext("tfacc-subagent-1", "prod-triage"),
		"/api/v2/incidentManagement/incidentFilters": ext("tfacc-plan-1"),
		"/api/v2/extendedAgent/scheduledtasks":       ext("daily-report"),
		"/api/v2/extendedAgent/httpTriggers":         ext("TFPROBE-trigger"),
		"/api/v2/extendedAgent/hooks":                ext("audit"),
		"/api/v2/extendedAgent/skills":               ext("tfacc-skill-1", "tfaccx-not-a-test-name"),
		"/api/v2/extendedAgent/tools":                ext("tfprobe-tool"),
		"/api/v2/extendedAgent/commonprompts":        ext("house-style"),
		"/api/v2/extendedAgent/connectors":           connectors,
		"/api/v2/repos":                              ext("tfacc-repo-1"),
		"/api/v2/plugins/installations":              {{"metadata": map[string]any{"name": "tfacc-pi-mp-1_plugin"}, "spec": map[string]any{}}},
		"/api/v2/extendedAgent/pluginMarketplaces":   ext("tfacc-mp-1"),
		"/api/v2/azuredevops/orgs":                   {{"name": "tfacc-ado-1", "authType": "ManagedIdentity"}, {"name": "contoso", "authType": "ManagedIdentity"}},
	}}
}

func (m *mockAgent) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.HasPrefix(r.URL.Path, "/api/v2/extendedAgent/a2aOutgoingConnections") {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!DOCTYPE html><html></html>"))
		return
	}
	if items, ok := m.lists[r.URL.Path]; ok && r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"value": items})
		return
	}
	base, rawName, _ := cutLast(r.URL.Path)
	name, err := url.PathUnescape(rawName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for _, item := range m.lists[base] {
		if itemName(item) != name {
			continue
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, item)
		case http.MethodDelete:
			m.deleted = append(m.deleted, name)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":"not found"}`))
}

func (m *mockAgent) deletedNames() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Clone(m.deleted)
	slices.Sort(out)
	return out
}

func itemName(item map[string]any) string {
	if md, ok := item["metadata"].(map[string]any); ok {
		name, _ := md["name"].(string)
		return name
	}
	name, _ := item["name"].(string)
	return name
}

func cutLast(p string) (string, string, bool) {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p, "", false
	}
	return p[:i], p[i+1:], true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func newClient(t *testing.T, endpoint string) *client.Client {
	t.Helper()
	c, err := client.New(client.Options{
		Endpoint:      endpoint,
		TokenScope:    "https://example.invalid/.default",
		Credential:    providertest.MockCredential{},
		RetryBackoffs: []time.Duration{time.Millisecond},
	})
	if err != nil {
		t.Fatalf("client.New: %v", err)
	}
	return c
}

var wantTestNames = []string{
	"TFPROBE-trigger",
	"tfacc-ado-1",
	"tfacc-kf-1",
	"tfacc-mp-1",
	"tfacc-pi-mp-1_plugin",
	"tfacc-plan-1",
	"tfacc-repo-1",
	"tfacc-skill-1",
	"tfacc-subagent-1",
	"tfprobe-tool",
}

func TestUnit_SweepDryRunDeletesNothing(t *testing.T) {
	t.Parallel()

	agent := newMockAgent()
	srv := httptest.NewServer(agent)
	defer srv.Close()

	var out bytes.Buffer
	res, err := sweep.Run(context.Background(), newClient(t, srv.URL), sweep.Kinds(), sweep.Options{Out: &out})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Matched != len(wantTestNames) || res.Deleted != 0 {
		t.Fatalf("result = %+v, want %d matched and 0 deleted\n%s", res, len(wantTestNames), out.String())
	}
	if got := agent.deletedNames(); len(got) != 0 {
		t.Fatalf("dry run sent DELETE for %v", got)
	}
	for _, name := range wantTestNames {
		if !strings.Contains(out.String(), "would delete ") || !strings.Contains(out.String(), " "+name+"\n") {
			t.Errorf("dry-run output does not list %s:\n%s", name, out.String())
		}
	}
	if !strings.Contains(out.String(), "skip a2a_outgoing_connection: list route unavailable") {
		t.Errorf("dry-run output does not report the unavailable route:\n%s", out.String())
	}
}

func TestUnit_SweepApplyDeletesOnlyTestNames(t *testing.T) {
	t.Parallel()

	agent := newMockAgent()
	srv := httptest.NewServer(agent)
	defer srv.Close()

	res, err := sweep.Run(context.Background(), newClient(t, srv.URL), sweep.Kinds(), sweep.Options{Apply: true})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Matched != len(wantTestNames) || res.Deleted != len(wantTestNames) {
		t.Fatalf("result = %+v, want %d matched and deleted", res, len(wantTestNames))
	}
	if got := agent.deletedNames(); !slices.Equal(got, wantTestNames) {
		t.Fatalf("deleted %v, want %v", got, wantTestNames)
	}
}

func TestUnit_SweepIsTestName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"tfacc-skill-1":  true,
		"TFPROBE-x":      true,
		"tfaccskill":     false,
		"prod-tfacc-1":   false,
		"":               false,
		"tfprobe":        false,
		"tfprobe-":       true,
		"my-tfprobe-xyz": false,
	} {
		if got := sweep.IsTestName(name); got != want {
			t.Errorf("IsTestName(%q) = %v, want %v", name, got, want)
		}
	}
}
