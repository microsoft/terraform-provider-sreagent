// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestUnit_BuiltinAgentsClient_UpdateSendsNullForRemovedFields(t *testing.T) {
	t.Parallel()

	var method string
	var body map[string]any
	c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"properties":{"allowAsTopLevelAgent":true,"allowAsSubagent":true,"customInstructions":"old"}}`))
			return
		}
		method = r.Method
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"azsre_incident_triage","type":"BuiltInAgent","properties":{"allowAsTopLevelAgent":false,"customInstructions":null}}`))
	})

	env, err := c.UpdateBuiltinAgent(t.Context(), "azsre_incident_triage", BuiltinAgentSettings{
		AllowAsTopLevelAgent: new(new(false)),
		CustomInstructions:   new(*string),
		AllowAsSubagent:      new(*bool),
	})
	if err != nil {
		t.Fatalf("UpdateBuiltinAgent() error: %v", err)
	}

	if env.Properties.AllowAsTopLevelAgent || env.Properties.CustomInstructions != nil {
		t.Fatal("unexpected built-in agent settings")
	}
	if method != http.MethodPatch {
		t.Fatalf("method = %s, want PATCH", method)
	}
	if body["name"] != "azsre_incident_triage" || body["type"] != "BuiltInAgent" {
		t.Fatalf("unexpected envelope: %v", body)
	}
	props, _ := body["properties"].(map[string]any)
	if len(props) != 3 || props["allowAsTopLevelAgent"] != false {
		t.Fatalf("properties = %v, want exactly the three writable settings", props)
	}
	for _, key := range []string{"customInstructions", "allowAsSubagent"} {
		if v, ok := props[key]; !ok || v != nil {
			t.Errorf("properties[%q] = %v (present %t), want an explicit null so the server resets it", key, v, ok)
		}
	}
}

func TestUnit_BuiltinAgentsClient_RejectsUnsafeWrites(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, properties string
		external         bool
	}{
		{"instructions", `{"allowAsTopLevelAgent":true,"customInstructions":"previous text"}`, false},
		{"restriction", `{"allowAsTopLevelAgent":false}`, false},
		{"external", `{"allowAsTopLevelAgent":true,"workspacePath":"managed"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s", r.Method)
				}
				_, _ = w.Write([]byte(`{"properties":` + tc.properties + `}`))
			})
			const name = "azsre_incident_triage"
			settings := BuiltinAgentSettings{CustomInstructions: new(new("new text"))}
			_, err := c.CreateBuiltinAgent(t.Context(), name, settings)
			if err == nil || strings.Contains(err.Error(), "previous text") {
				t.Fatalf("unexpected adoption result: %v", err)
			}
			if !tc.external {
				if !IsAlreadyExists(err) {
					t.Errorf("expected import requirement, got %v", err)
				}
				return
			}
			if !strings.Contains(err.Error(), "externally managed") {
				t.Errorf("expected ownership error, got %v", err)
			}
			if _, err := c.UpdateBuiltinAgent(t.Context(), name, settings); err == nil {
				t.Error("update accepted external owner")
			}
			if err := c.ResetBuiltinAgent(t.Context(), name); err == nil {
				t.Error("reset accepted external owner")
			}
		})
	}
}

func TestUnit_BuiltinAgentsClient_RedactsEchoedInstructions(t *testing.T) {
	t.Parallel()

	c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"properties":{"allowAsTopLevelAgent":false,"allowAsSubagent":true}}`))
			return
		}
		var body struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Properties) != 1 || body.Properties["customInstructions"] != "new text" {
			t.Error("expected a PATCH of customInstructions only")
		}
		http.Error(w, "previous text and new text", http.StatusBadRequest)
	})
	_, err := c.UpdateBuiltinAgent(t.Context(), "azsre_incident_triage", BuiltinAgentSettings{CustomInstructions: new(new("new text"))})
	if err == nil || !strings.Contains(err.Error(), "400") || strings.Contains(err.Error(), "text") {
		t.Fatalf("expected HTTP status without instructions, got %v", err)
	}
}
