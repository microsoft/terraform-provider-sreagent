// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package providertest provides shared mock-credential and provider-factory helpers for unit tests.
package providertest

import (
	"context"
	"fmt"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
)

// MockToken is the bearer token returned by MockCredential.
const MockToken = "mock-sre-token"

// MockCredential implements auth.TokenCredential for offline mock-HTTP tests.
type MockCredential struct{}

// GetToken returns a static mock token valid for one hour.
func (MockCredential) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{
		Token:     MockToken,
		ExpiresOn: time.Now().Add(time.Hour),
	}, nil
}

// ProviderFactories returns protocol v6 provider factories wired with MockCredential,
// isolated environment lookups, and millisecond retry backoffs.
func ProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return ProviderFactoriesWithARMEndpoint("")
}

// ProviderFactoriesWithARMEndpoint returns protocol v6 provider factories wired with
// MockCredential, isolated environment lookups, millisecond retry backoffs, and an
// optional ARM endpoint override for testing ARM discovery.
func ProviderFactoriesWithARMEndpoint(armEndpoint string) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"sreagent": providerserver.NewProtocol6WithError(provider.NewWithOptions(provider.TestOptions{
			Version:       "test",
			Credential:    MockCredential{},
			LookupEnv:     func(string) (string, bool) { return "", false },
			ARMEndpoint:   armEndpoint,
			RetryBackoffs: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
		})()),
	}
}

// ProviderBlock renders a Terraform provider configuration targeting endpoint.
func ProviderBlock(endpoint string) string {
	return fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}
`, endpoint)
}
