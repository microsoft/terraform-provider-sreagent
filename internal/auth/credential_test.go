// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveMethodPrecedence(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cfg     Config
		want    Method
		wantErr bool
	}{
		{
			name: "default falls back to Azure CLI",
			cfg:  Config{},
			want: MethodCLI,
		},
		{
			name: "MSI beats OIDC, azd, CLI, cert, and secret",
			cfg: Config{
				UseMSI:            true,
				UseOIDC:           true,
				UseDevCLI:         true,
				UseCLI:            true,
				UseCLISet:         true,
				ClientCertificate: "cert",
				ClientSecret:      "secret",
			},
			want: MethodMSI,
		},
		{
			name: "OIDC beats azd, CLI, cert, and secret",
			cfg: Config{
				UseOIDC:           true,
				UseDevCLI:         true,
				UseCLI:            true,
				UseCLISet:         true,
				ClientCertificate: "cert",
				ClientSecret:      "secret",
			},
			want: MethodOIDC,
		},
		{
			name: "azd beats CLI, cert, and secret",
			cfg: Config{
				UseDevCLI:         true,
				UseCLI:            true,
				UseCLISet:         true,
				ClientCertificate: "cert",
				ClientSecret:      "secret",
			},
			want: MethodDevCLI,
		},
		{
			name: "explicit CLI beats cert and secret",
			cfg: Config{
				UseCLI:            true,
				UseCLISet:         true,
				ClientCertificate: "cert",
				ClientSecret:      "secret",
			},
			want: MethodCLI,
		},
		{
			name: "client certificate beats client secret when CLI not explicitly set",
			cfg: Config{
				ClientCertificate: "cert",
				ClientSecret:      "secret",
			},
			want: MethodClientCertificate,
		},
		{
			name: "client secret selected when CLI not explicitly set",
			cfg: Config{
				ClientSecret: "secret",
			},
			want: MethodClientSecret,
		},
		{
			name: "error when CLI explicitly disabled and no other auth configured",
			cfg: Config{
				UseCLI:    false,
				UseCLISet: true,
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveMethod(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ResolveMethod() expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveMethod() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("ResolveMethod() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNewCredentialValidation(t *testing.T) {
	t.Parallel()

	t.Run("client secret requires tenant and client id", func(t *testing.T) {
		t.Parallel()
		_, _, err := NewCredential(Config{
			ClientSecret: "top-secret",
		})
		if err == nil {
			t.Fatal("expected error when tenant_id/client_id missing")
		}
	})

	t.Run("client secret succeeds with required fields", func(t *testing.T) {
		t.Parallel()
		cred, method, err := NewCredential(Config{
			TenantID:     "00000000-0000-0000-0000-000000000001",
			ClientID:     "00000000-0000-0000-0000-000000000002",
			ClientSecret: "top-secret",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != MethodClientSecret {
			t.Fatalf("method = %q, want %q", method, MethodClientSecret)
		}
		if cred == nil {
			t.Fatal("expected non-nil credential")
		}
	})

	t.Run("OIDC succeeds with inline token", func(t *testing.T) {
		t.Parallel()
		cred, method, err := NewCredential(Config{
			UseOIDC:   true,
			TenantID:  "00000000-0000-0000-0000-000000000001",
			ClientID:  "00000000-0000-0000-0000-000000000002",
			OIDCToken: "eyJhbGciOiJSUzI1NiJ9.payload.sig",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != MethodOIDC {
			t.Fatalf("method = %q, want %q", method, MethodOIDC)
		}
		if cred == nil {
			t.Fatal("expected non-nil credential")
		}
	})

	t.Run("MSI succeeds", func(t *testing.T) {
		t.Parallel()
		cred, method, err := NewCredential(Config{
			UseMSI:   true,
			ClientID: "00000000-0000-0000-0000-000000000002",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if method != MethodMSI {
			t.Fatalf("method = %q, want %q", method, MethodMSI)
		}
		if cred == nil {
			t.Fatal("expected non-nil credential")
		}
	})
}

func TestBuildOIDCAssertionFunc_RequestEndpoints(t *testing.T) {
	t.Parallel()

	t.Run("GitHub Actions GET endpoint", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotAudience, gotAuth string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotAudience = r.URL.Query().Get("audience")
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"value":"gh-oidc-jwt"}`))
		}))
		t.Cleanup(srv.Close)

		fn, err := buildOIDCAssertionFunc(Config{
			OIDCRequestURL:   srv.URL + "/token",
			OIDCRequestToken: "req-secret",
		})
		if err != nil {
			t.Fatalf("buildOIDCAssertionFunc() error: %v", err)
		}
		tok, err := fn(context.Background())
		if err != nil {
			t.Fatalf("assertion call error: %v", err)
		}
		if tok != "gh-oidc-jwt" || gotMethod != http.MethodGet || gotAudience != "api://AzureADTokenExchange" || gotAuth != "Bearer req-secret" {
			t.Fatalf("unexpected OIDC request/response: tok=%q method=%q audience=%q auth=%q", tok, gotMethod, gotAudience, gotAuth)
		}
	})

	t.Run("Azure DevOps Pipelines POST endpoint", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotConnID, gotAPIVer string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotConnID = r.URL.Query().Get("serviceConnectionId")
			gotAPIVer = r.URL.Query().Get("api-version")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"oidcToken":"ado-oidc-jwt"}`))
		}))
		t.Cleanup(srv.Close)

		fn, err := buildOIDCAssertionFunc(Config{
			OIDCRequestURL:                 srv.URL + "/oidctoken",
			OIDCRequestToken:               "sys-token",
			AzureDevOpsServiceConnectionID: "sc-123",
		})
		if err != nil {
			t.Fatalf("buildOIDCAssertionFunc() error: %v", err)
		}
		tok, err := fn(context.Background())
		if err != nil {
			t.Fatalf("assertion call error: %v", err)
		}
		if tok != "ado-oidc-jwt" || gotMethod != http.MethodPost || gotConnID != "sc-123" || gotAPIVer != "7.1" {
			t.Fatalf("unexpected ADO OIDC request/response: tok=%q method=%q connID=%q apiVer=%q", tok, gotMethod, gotConnID, gotAPIVer)
		}
	})
}
