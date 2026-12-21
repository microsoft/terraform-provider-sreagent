// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providertest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

var (
	accCredentialOnce sync.Once
	accCredential     auth.TokenCredential
	accCredentialErr  error
)

// AccCredential returns one credential for every acceptance test in the test
// binary, resolved from the environment like the provider. Without it, each
// Terraform command in each test configures the provider again and starts a
// new Azure CLI process or OIDC token exchange, and parallel Azure CLI calls
// contend for the MSAL token cache lock.
func AccCredential() (auth.TokenCredential, error) {
	accCredentialOnce.Do(func() {
		resolved, diags := providerconfig.Resolve(providerconfig.ProviderModel{}, os.LookupEnv)
		if diags.HasError() {
			accCredentialErr = fmt.Errorf("resolving acceptance test config: %v", diags)
			return
		}
		cred, _, err := auth.NewCredential(resolved.Auth)
		if err != nil {
			accCredentialErr = fmt.Errorf("creating Azure credential: %w", err)
			return
		}
		accCredential = newCachingCredential(cred)
	})
	return accCredential, accCredentialErr
}

// cachingCredential serializes token requests, reuses a token until five
// minutes before it expires, and retries failed requests with jittered
// backoff.
type cachingCredential struct {
	inner   auth.TokenCredential
	backoff func(attempt int) time.Duration

	mu     sync.Mutex
	tokens map[string]azcore.AccessToken
}

const cachingCredentialAttempts = 4

func newCachingCredential(inner auth.TokenCredential) *cachingCredential {
	return &cachingCredential{
		inner: inner,
		backoff: func(attempt int) time.Duration {
			return time.Duration(attempt)*2*time.Second + rand.N(time.Second)
		},
		tokens: map[string]azcore.AccessToken{},
	}
}

// GetToken implements auth.TokenCredential.
func (c *cachingCredential) GetToken(ctx context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	key := opts.TenantID + "|" + strings.Join(opts.Scopes, " ")
	c.mu.Lock()
	defer c.mu.Unlock()
	if tok, ok := c.tokens[key]; ok && time.Until(tok.ExpiresOn) > 5*time.Minute {
		return tok, nil
	}
	var lastErr error
	for attempt := range cachingCredentialAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return azcore.AccessToken{}, ctx.Err()
			case <-time.After(c.backoff(attempt)):
			}
		}
		tok, err := c.inner.GetToken(ctx, opts)
		if err == nil {
			c.tokens[key] = tok
			return tok, nil
		}
		lastErr = err
	}
	return azcore.AccessToken{}, lastErr
}
