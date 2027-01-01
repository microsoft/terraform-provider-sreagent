// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package provider

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/core"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/a2a_incoming_connection"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/a2a_outgoing_connection"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/agent_settings"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/azure_devops_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/azure_devops_settings"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/builtin_agent"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/client_config"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/common_prompt"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/gitlab_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/hook"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/http_trigger"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/knowledge_file"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/kusto_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/link_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/mcp_server"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/plugin_installation"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/plugin_marketplace"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/python_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/repository"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/response_plan"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/scheduled_task"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/skill"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/subagent"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/trusted_ca_certificate"
)

// TestOptions customizes provider wiring for unit and mock-HTTP tests.
type TestOptions struct {
	Version       string
	Credential    auth.TokenCredential
	LookupEnv     providerconfig.EnvLookup
	ARMEndpoint   string
	RetryBackoffs []time.Duration
}

// New returns a provider constructor for the given build version.
func New(version string) func() provider.Provider {
	return NewWithOptions(TestOptions{Version: version})
}

// NewWithCredential returns a provider constructor that injects a custom TokenCredential
// and optional environment lookup function, intended for unit and mock acceptance tests.
func NewWithCredential(version string, cred auth.TokenCredential, lookupEnv providerconfig.EnvLookup) func() provider.Provider {
	return NewWithOptions(TestOptions{
		Version:    version,
		Credential: cred,
		LookupEnv:  lookupEnv,
	})
}

// NewWithOptions returns a provider constructor with every resource and data
// source registered and the given test overrides applied.
func NewWithOptions(opts TestOptions) func() provider.Provider {
	return core.New(core.Options{
		Version:       opts.Version,
		Credential:    opts.Credential,
		LookupEnv:     opts.LookupEnv,
		ARMEndpoint:   opts.ARMEndpoint,
		RetryBackoffs: opts.RetryBackoffs,
		Resources:     resources(),
		DataSources:   dataSources(),
	})
}

func resources() []func() resource.Resource {
	return []func() resource.Resource{
		a2a_incoming_connection.NewResource,
		a2a_outgoing_connection.NewResource,
		agent_settings.NewResource,
		azure_devops_auth.NewResource,
		azure_devops_settings.NewResource,
		builtin_agent.NewResource,
		common_prompt.NewResource,
		github_auth.NewResource,
		gitlab_auth.NewResource,
		hook.NewResource,
		http_trigger.NewResource,
		knowledge_file.NewResource,
		kusto_tool.NewResource,
		link_tool.NewResource,
		mcp_server.NewResource,
		plugin_installation.NewResource,
		plugin_marketplace.NewResource,
		python_tool.NewResource,
		repository.NewResource,
		response_plan.NewResource,
		scheduled_task.NewResource,
		skill.NewResource,
		subagent.NewResource,
		trusted_ca_certificate.NewResource,
	}
}

func dataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		a2a_incoming_connection.NewDataSource,
		a2a_outgoing_connection.NewDataSource,
		agent_settings.NewDataSource,
		azure_devops_auth.NewDataSource,
		azure_devops_settings.NewDataSource,
		builtin_agent.NewDataSource,
		client_config.NewDataSource,
		common_prompt.NewDataSource,
		github_auth.NewDataSource,
		gitlab_auth.NewDataSource,
		hook.NewDataSource,
		http_trigger.NewDataSource,
		knowledge_file.NewDataSource,
		kusto_tool.NewDataSource,
		link_tool.NewDataSource,
		mcp_server.NewDataSource,
		plugin_installation.NewDataSource,
		plugin_marketplace.NewDataSource,
		python_tool.NewDataSource,
		repository.NewDataSource,
		response_plan.NewDataSource,
		scheduled_task.NewDataSource,
		skill.NewDataSource,
		subagent.NewDataSource,
		trusted_ca_certificate.NewDataSource,
	}
}
