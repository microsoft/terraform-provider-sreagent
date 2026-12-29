// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newSettingsTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := New(Options{Endpoint: srv.URL, TokenScope: "scope", Credential: &staticCredential{token: "t"}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestUnit_TrustedCAEntry_UpdateKeepsUnmodeledKeys(t *testing.T) {
	t.Parallel()

	var put map[string]any
	c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		entry := `{"hostPattern":"*.example.com","certificates":[{"thumbprint":"aa","pem":"old"}],"note":"keep"}`
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&put)
			_, _ = w.Write([]byte(entry))
			return
		}
		_, _ = w.Write([]byte(`{"value":[` + entry + `]}`))
	})

	if _, err := c.UpdateTrustedCAEntry(t.Context(), "*.example.com", []string{"new"}); err != nil {
		t.Fatal(err)
	}
	certs, _ := put["certificates"].([]any)
	if put["note"] != "keep" || put["hostPattern"] != "*.example.com" || len(certs) != 1 || certs[0] != "new" {
		t.Fatalf("unexpected PUT body: %v", put)
	}
}

func TestUnit_TrustedCAEntry_MalformedListIsNotNotFound(t *testing.T) {
	t.Parallel()

	for _, body := range []string{`{}`, `{"value":null}`, `{"value":[{}]}`, `{"value":[],"nextLink":"next"}`} {
		c := newSettingsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		})
		if _, err := c.GetTrustedCAEntry(t.Context(), "*.example.com"); err == nil || IsNotFound(err) {
			t.Errorf("body %s: got %v, want an error that keeps Terraform state", body, err)
		}
	}
}

func TestUnit_TrustedCAEntry_DeleteEscapesPattern(t *testing.T) {
	t.Parallel()

	var rawQuery string
	c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			if rawQuery == "" {
				_, _ = w.Write([]byte(`{"value":[{"hostPattern":"*.example.com"}]}`))
			} else {
				_, _ = w.Write([]byte(`{"value":[]}`))
			}
			return
		}
		rawQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound"}}`))
	})
	if err := c.DeleteTrustedCAEntry(t.Context(), "*.example.com"); err != nil {
		t.Fatal(err)
	}

	if rawQuery != "hostPattern=%2A.example.com" {
		t.Fatalf("unexpected query %q", rawQuery)
	}
}

func TestUnit_TrustedCAEntry_NoMutationWithoutWritableEntry(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing collection", http.StatusNotFound, `{"message":"route not found"}`},
		{"external owner", http.StatusOK, `{"value":[{"hostPattern":"*.example.com","sourceCodeRepo":"managed"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newSettingsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s", r.Method)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			const pattern = "*.example.com"
			if _, err := c.GetTrustedCAEntry(t.Context(), pattern); tc.status == http.StatusNotFound && (err == nil || IsNotFound(err)) {
				t.Errorf("collection 404 must preserve state: %v", err)
			}
			if _, err := c.CreateTrustedCAEntry(t.Context(), pattern, []string{"new"}); err == nil {
				t.Error("create succeeded")
			}
			if _, err := c.UpdateTrustedCAEntry(t.Context(), pattern, []string{"new"}); err == nil {
				t.Error("update succeeded")
			}
			if err := c.DeleteTrustedCAEntry(t.Context(), pattern); err == nil {
				t.Error("delete succeeded")
			}
		})
	}
}
