// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newGitLabTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := New(Options{
		Endpoint:      srv.URL,
		TokenScope:    "https://azuresre.dev/.default",
		Credential:    &staticCredential{token: "t"},
		RetryBackoffs: []time.Duration{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestGitLabAuthRequiresExplicitStatus(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"empty":   "",
		"missing": `{"authType":"Pat"}`,
		"null":    `{"configured":null}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c := newGitLabTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s after an inconclusive status check", r.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			})
			if _, err := c.GetGitLabAuth(context.Background()); err == nil || IsNotFound(err) {
				t.Errorf("GetGitLabAuth error = %v, want invalid status", err)
			}
			if _, err := c.CreateGitLabAuth(context.Background(), "test"); err == nil {
				t.Error("create accepted an inconclusive preflight")
			}
		})
	}
}

func TestGitLabAuthErrorOmitsResponseBody(t *testing.T) {
	t.Parallel()

	c := newGitLabTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("x-ms-request-id", "test-request")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid test-credential"}`))
	})
	_, err := c.PutGitLabAuth(context.Background(), "test-credential")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.RequestID != "test-request" || apiErr.StatusCode != http.StatusBadRequest {
		t.Fatal("expected HTTP status and request ID")
	}
	if apiErr.Body != "" || strings.Contains(err.Error(), "test-credential") {
		t.Error("GitLab diagnostic included the response body")
	}
}

func TestGitLabAuthDeleteRequiresConfirmedAbsence(t *testing.T) {
	t.Parallel()

	for name, status := range map[string]string{
		"stopped":    "",
		"configured": `{"configured":true}`,
		"absent":     `{"configured":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newGitLabTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if status == "" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if r.Method == http.MethodDelete {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"status":404}`))
					return
				}
				_, _ = w.Write([]byte(status))
			})
			if err := c.DeleteGitLabAuth(context.Background()); (err == nil) != (name == "absent") {
				t.Errorf("unexpected delete result: %v", err)
			}
		})
	}
}
