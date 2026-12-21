// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

type countingCredential struct {
	calls     int
	failFirst int
	expiresIn time.Duration
}

func (c *countingCredential) GetToken(context.Context, policy.TokenRequestOptions) (azcore.AccessToken, error) {
	c.calls++
	if c.calls <= c.failFirst {
		return azcore.AccessToken{}, errors.New("token cache lock busy")
	}
	return azcore.AccessToken{Token: "t", ExpiresOn: time.Now().Add(c.expiresIn)}, nil
}

func newTestCachingCredential(inner *countingCredential) *cachingCredential {
	c := newCachingCredential(inner)
	c.backoff = func(int) time.Duration { return time.Millisecond }
	return c
}

func TestUnit_CachingCredentialReusesTokenPerScope(t *testing.T) {
	t.Parallel()

	inner := &countingCredential{expiresIn: time.Hour}
	c := newTestCachingCredential(inner)
	ctx := context.Background()
	scopeA := policy.TokenRequestOptions{Scopes: []string{"a/.default"}}
	for range 3 {
		if _, err := c.GetToken(ctx, scopeA); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{"b/.default"}}); err != nil {
		t.Fatal(err)
	}
	if inner.calls != 2 {
		t.Fatalf("inner credential called %d times, want 2 (one per scope)", inner.calls)
	}
}

func TestUnit_CachingCredentialRefreshesNearExpiry(t *testing.T) {
	t.Parallel()

	inner := &countingCredential{expiresIn: time.Minute}
	c := newTestCachingCredential(inner)
	for range 2 {
		if _, err := c.GetToken(context.Background(), policy.TokenRequestOptions{Scopes: []string{"a"}}); err != nil {
			t.Fatal(err)
		}
	}
	if inner.calls != 2 {
		t.Fatalf("inner credential called %d times, want 2 for a token that expires within five minutes", inner.calls)
	}
}

func TestUnit_CachingCredentialRetriesThenFails(t *testing.T) {
	t.Parallel()

	inner := &countingCredential{failFirst: 2, expiresIn: time.Hour}
	if _, err := newTestCachingCredential(inner).GetToken(context.Background(), policy.TokenRequestOptions{}); err != nil {
		t.Fatalf("expected success after retries: %v", err)
	}
	if inner.calls != 3 {
		t.Fatalf("inner credential called %d times, want 3", inner.calls)
	}

	always := &countingCredential{failFirst: 100}
	if _, err := newTestCachingCredential(always).GetToken(context.Background(), policy.TokenRequestOptions{}); err == nil {
		t.Fatal("expected an error after every attempt failed")
	}
	if always.calls != cachingCredentialAttempts {
		t.Fatalf("inner credential called %d times, want %d", always.calls, cachingCredentialAttempts)
	}
}
