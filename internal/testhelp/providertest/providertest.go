// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package providertest provides shared mock-credential and provider-factory helpers for unit tests.
//
// Factories register only the resource and data source constructors a test
// passes, such as hook.NewResource and hook.NewDataSource. Test binaries then
// depend on the services they exercise instead of every service, so editing one
// service does not invalidate the cached results of the others.
package providertest

import (
	"context"
	"fmt"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/core"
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
// isolated environment lookups, and millisecond retry backoffs. Each service must be
// a resource or data source constructor, such as hook.NewResource.
func ProviderFactories(services ...any) map[string]func() (tfprotov6.ProviderServer, error) {
	return ProviderFactoriesWithARMEndpoint("", services...)
}

// ProviderFactoriesWithARMEndpoint returns protocol v6 provider factories wired with
// MockCredential, isolated environment lookups, millisecond retry backoffs, and an
// optional ARM endpoint override for testing ARM discovery.
func ProviderFactoriesWithARMEndpoint(armEndpoint string, services ...any) map[string]func() (tfprotov6.ProviderServer, error) {
	opts := withServices(core.Options{
		Version:       "test",
		Credential:    MockCredential{},
		LookupEnv:     func(string) (string, bool) { return "", false },
		ARMEndpoint:   armEndpoint,
		RetryBackoffs: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
	}, services)
	return map[string]func() (tfprotov6.ProviderServer, error){
		"sreagent": providerserver.NewProtocol6WithError(core.New(opts)()),
	}
}

// AccProviderFactories returns protocol v6 provider factories for live
// acceptance tests. The provider resolves settings from the environment like a
// released build and uses the shared AccCredential. When the environment does
// not resolve to a credential, the provider resolves it itself and reports
// the configuration error.
func AccProviderFactories(services ...any) map[string]func() (tfprotov6.ProviderServer, error) {
	opts := core.Options{Version: "acc"}
	if cred, err := AccCredential(); err == nil {
		opts.Credential = cred
	}
	return map[string]func() (tfprotov6.ProviderServer, error){
		"sreagent": providerserver.NewProtocol6WithError(core.New(withServices(opts, services))()),
	}
}

func withServices(opts core.Options, services []any) core.Options {
	for _, s := range services {
		switch ctor := s.(type) {
		case func() resource.Resource:
			opts.Resources = append(opts.Resources, ctor)
		case func() datasource.DataSource:
			opts.DataSources = append(opts.DataSources, ctor)
		default:
			panic(fmt.Sprintf("providertest: %T is not a resource or data source constructor", s))
		}
	}
	return opts
}

// ProviderBlock renders a Terraform provider configuration targeting endpoint.
func ProviderBlock(endpoint string) string {
	return fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}
`, endpoint)
}
