// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/cloud"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
)

// TokenCredential abstracts Microsoft Entra token acquisition so tests can mock credentials.
type TokenCredential interface {
	GetToken(ctx context.Context, options policy.TokenRequestOptions) (azcore.AccessToken, error)
}

// Method identifies the selected Azure authentication mechanism.
type Method string

const (
	MethodMSI               Method = "msi"
	MethodOIDC              Method = "oidc"
	MethodDevCLI            Method = "azd"
	MethodCLI               Method = "cli"
	MethodClientCertificate Method = "client_certificate"
	MethodClientSecret      Method = "client_secret"
)

// ResolveMethod selects the authentication method using the provider precedence order:
// MSI -> OIDC -> azd -> Azure CLI (explicit) -> client certificate -> client secret,
// defaulting to Azure CLI when no other method is configured and use_cli is not explicitly false.
func ResolveMethod(cfg Config) (Method, error) {
	switch {
	case cfg.UseMSI:
		return MethodMSI, nil
	case cfg.UseOIDC:
		return MethodOIDC, nil
	case cfg.UseDevCLI:
		return MethodDevCLI, nil
	case cfg.UseCLISet && cfg.UseCLI:
		return MethodCLI, nil
	case strings.TrimSpace(cfg.ClientCertificate) != "":
		return MethodClientCertificate, nil
	case strings.TrimSpace(cfg.ClientSecret) != "":
		return MethodClientSecret, nil
	case !cfg.UseCLISet || cfg.UseCLI:
		return MethodCLI, nil
	default:
		return "", errors.New("no authentication method configured: enable use_msi, use_oidc, use_dev_cli, or use_cli, or supply client_certificate/client_secret")
	}
}

// NewCredential builds an azidentity credential matching cfg and returns the chosen method.
func NewCredential(cfg Config) (TokenCredential, Method, error) {
	method, err := ResolveMethod(cfg)
	if err != nil {
		return nil, "", err
	}

	clientOpts := azcore.ClientOptions{
		Cloud: cloud.AzurePublic,
	}

	switch method {
	case MethodMSI:
		opts := &azidentity.ManagedIdentityCredentialOptions{
			ClientOptions: clientOpts,
		}
		if strings.TrimSpace(cfg.ClientID) != "" {
			opts.ID = azidentity.ClientID(strings.TrimSpace(cfg.ClientID))
		}
		cred, err := azidentity.NewManagedIdentityCredential(opts)
		if err != nil {
			return nil, method, fmt.Errorf("creating managed identity credential: %w", err)
		}
		return cred, method, nil

	case MethodOIDC:
		if strings.TrimSpace(cfg.TenantID) == "" || strings.TrimSpace(cfg.ClientID) == "" {
			return nil, method, errors.New("OIDC authentication requires both tenant_id and client_id")
		}
		assertionFunc, err := buildOIDCAssertionFunc(cfg)
		if err != nil {
			return nil, method, err
		}
		opts := &azidentity.ClientAssertionCredentialOptions{
			ClientOptions: clientOpts,
		}
		cred, err := azidentity.NewClientAssertionCredential(
			strings.TrimSpace(cfg.TenantID),
			strings.TrimSpace(cfg.ClientID),
			assertionFunc,
			opts,
		)
		if err != nil {
			return nil, method, fmt.Errorf("creating OIDC credential: %w", err)
		}
		return cred, method, nil

	case MethodDevCLI:
		opts := &azidentity.AzureDeveloperCLICredentialOptions{
			TenantID: strings.TrimSpace(cfg.TenantID),
		}
		cred, err := azidentity.NewAzureDeveloperCLICredential(opts)
		if err != nil {
			return nil, method, fmt.Errorf("creating Azure Developer CLI credential: %w", err)
		}
		return cred, method, nil

	case MethodCLI:
		opts := &azidentity.AzureCLICredentialOptions{
			TenantID: strings.TrimSpace(cfg.TenantID),
		}
		cred, err := azidentity.NewAzureCLICredential(opts)
		if err != nil {
			return nil, method, fmt.Errorf("creating Azure CLI credential: %w", err)
		}
		return cred, method, nil

	case MethodClientCertificate:
		if strings.TrimSpace(cfg.TenantID) == "" || strings.TrimSpace(cfg.ClientID) == "" {
			return nil, method, errors.New("client certificate authentication requires both tenant_id and client_id")
		}
		certBytes, err := loadCertificateBytes(cfg.ClientCertificate)
		if err != nil {
			return nil, method, fmt.Errorf("loading client certificate: %w", err)
		}
		var password []byte
		if cfg.ClientCertificatePassword != "" {
			password = []byte(cfg.ClientCertificatePassword)
		}
		certs, key, err := azidentity.ParseCertificates(certBytes, password)
		if err != nil {
			return nil, method, fmt.Errorf("parsing client certificate: %w", err)
		}
		opts := &azidentity.ClientCertificateCredentialOptions{
			ClientOptions: clientOpts,
		}
		cred, err := azidentity.NewClientCertificateCredential(
			strings.TrimSpace(cfg.TenantID),
			strings.TrimSpace(cfg.ClientID),
			certs,
			key,
			opts,
		)
		if err != nil {
			return nil, method, fmt.Errorf("creating client certificate credential: %w", err)
		}
		return cred, method, nil

	case MethodClientSecret:
		if strings.TrimSpace(cfg.TenantID) == "" || strings.TrimSpace(cfg.ClientID) == "" {
			return nil, method, errors.New("client secret authentication requires both tenant_id and client_id")
		}
		opts := &azidentity.ClientSecretCredentialOptions{
			ClientOptions: clientOpts,
		}
		cred, err := azidentity.NewClientSecretCredential(
			strings.TrimSpace(cfg.TenantID),
			strings.TrimSpace(cfg.ClientID),
			cfg.ClientSecret,
			opts,
		)
		if err != nil {
			return nil, method, fmt.Errorf("creating client secret credential: %w", err)
		}
		return cred, method, nil

	default:
		return nil, method, fmt.Errorf("unsupported authentication method %q", method)
	}
}

func buildOIDCAssertionFunc(cfg Config) (func(context.Context) (string, error), error) {
	if tok := strings.TrimSpace(cfg.OIDCToken); tok != "" {
		return func(context.Context) (string, error) {
			return tok, nil
		}, nil
	}
	if filePath := strings.TrimSpace(cfg.OIDCTokenFilePath); filePath != "" {
		return func(context.Context) (string, error) {
			raw, err := os.ReadFile(filePath)
			if err != nil {
				return "", fmt.Errorf("reading OIDC token file: %w", err)
			}
			tok := strings.TrimSpace(string(raw))
			if tok == "" {
				return "", errors.New("OIDC token file is empty")
			}
			return tok, nil
		}, nil
	}
	if reqURL := strings.TrimSpace(cfg.OIDCRequestURL); reqURL != "" && strings.TrimSpace(cfg.OIDCRequestToken) != "" {
		reqToken := strings.TrimSpace(cfg.OIDCRequestToken)
		adoConnID := strings.TrimSpace(cfg.AzureDevOpsServiceConnectionID)
		httpClient := &http.Client{Timeout: 30 * time.Second}
		return func(ctx context.Context) (string, error) {
			parsed, err := url.Parse(reqURL)
			if err != nil {
				return "", fmt.Errorf("parsing OIDC request URL: %w", err)
			}

			method := http.MethodGet
			q := parsed.Query()
			if adoConnID != "" {
				method = http.MethodPost
				if q.Get("api-version") == "" {
					q.Set("api-version", "7.1")
				}
				q.Set("serviceConnectionId", adoConnID)
			} else if q.Get("audience") == "" {
				q.Set("audience", "api://AzureADTokenExchange")
			}
			parsed.RawQuery = q.Encode()

			req, err := http.NewRequestWithContext(ctx, method, parsed.String(), nil)
			if err != nil {
				return "", fmt.Errorf("creating OIDC token request: %w", err)
			}
			req.Header.Set("Authorization", "Bearer "+reqToken)
			req.Header.Set("Accept", "application/json")
			if method == http.MethodPost {
				req.Header.Set("Content-Type", "application/json")
			}

			resp, err := httpClient.Do(req)
			if err != nil {
				return "", fmt.Errorf("requesting OIDC token: %w", err)
			}
			defer func() { _ = resp.Body.Close() }()

			body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			if err != nil {
				return "", fmt.Errorf("reading OIDC token response: %w", err)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return "", fmt.Errorf("OIDC token endpoint returned status %d", resp.StatusCode)
			}

			var payload struct {
				Value     string `json:"value"`
				OIDCToken string `json:"oidcToken"`
			}
			if err := json.Unmarshal(body, &payload); err != nil {
				return "", fmt.Errorf("decoding OIDC token response: %w", err)
			}
			token := strings.TrimSpace(payload.Value)
			if adoConnID != "" && strings.TrimSpace(payload.OIDCToken) != "" {
				token = strings.TrimSpace(payload.OIDCToken)
			} else if token == "" {
				token = strings.TrimSpace(payload.OIDCToken)
			}
			if token == "" {
				return "", errors.New("OIDC token endpoint returned an empty token")
			}
			return token, nil
		}, nil
	}

	return nil, errors.New("OIDC authentication requires an OIDC token, token file path, or OIDC request URL and token")
}

func loadCertificateBytes(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("empty certificate input")
	}
	if strings.Contains(trimmed, "-----BEGIN ") {
		return []byte(trimmed), nil
	}
	if info, err := os.Stat(trimmed); err == nil && !info.IsDir() {
		return os.ReadFile(trimmed)
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("certificate is neither PEM, an existing file path, nor valid base64: %w", err)
	}
	return decoded, nil
}
