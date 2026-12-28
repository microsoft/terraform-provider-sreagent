---
page_title: "Provider: SRE Agent"
description: |-
  Configure Azure SRE Agent data-plane resources using Microsoft Entra authentication.
---

# SRE Agent Provider

The SRE Agent provider (`registry.terraform.io/microsoft/sreagent`) interacts
with the Azure SRE Agent data plane using Terraform Plugin Framework
(protocol v6) and Microsoft Entra authentication.

## Example Usage

```terraform
terraform {
  required_providers {
    sreagent = {
      source  = "microsoft/sreagent"
      version = "~> 0.1"
    }
  }
}

provider "sreagent" {
  endpoint = "https://my-sre-agent.eastus2.azuresre.ai"
  use_cli  = true
}
```

## Authentication

Choose the authentication method that matches your execution environment.
Avoid static service principal secrets (`client_secret`) and certificates
(`client_certificate`) for new deployments; they exist only for legacy
authentication workflows.

### Local Development (Recommended: Azure CLI)

For local development, sign in with `az login` and use Azure CLI
authentication (also the default when no other method is configured):

```terraform
provider "sreagent" {
  endpoint = "https://my-sre-agent.eastus2.azuresre.ai"
  use_cli  = true
}
```

### CI/CD Pipelines (Recommended: OpenID Connect)

For GitHub Actions, Azure DevOps Pipelines, and other automated workflows, use
federated OpenID Connect (`use_oidc = true`) so no long-lived credentials are
stored:

```terraform
# GitHub Actions: set ARM_TENANT_ID / SREAGENT_TENANT_ID and
# ARM_CLIENT_ID / SREAGENT_CLIENT_ID (ACTIONS_ID_TOKEN_REQUEST_* env vars
# are detected automatically when id-token: write is granted).
provider "sreagent" {
  agent_resource_id = var.sre_agent_resource_id
  use_oidc          = true
}
```

For Azure DevOps Pipelines, also set `azure_devops_service_connection_id` (or
`SREAGENT_ADO_PIPELINE_SERVICE_CONNECTION_ID` /
`ARM_ADO_PIPELINE_SERVICE_CONNECTION_ID`).

### Azure-Hosted Runners (Recommended: Managed Identity)

When Terraform runs on an Azure VM, AKS pod, or Azure Container Apps job with
an attached managed identity, enable managed identity authentication:

```terraform
provider "sreagent" {
  agent_resource_id = var.sre_agent_resource_id
  use_msi           = true
  # Optional: set client_id when selecting a specific user-assigned identity.
  # client_id       = var.uami_client_id
}
```

### Legacy Workflows Only (Not Recommended: Client Certificate or Secret)

Service principal certificates and secrets require secret distribution and
rotation and are provided only for legacy workflows where OIDC or Managed
Identity cannot be used. Prefer passing secret values via environment
variables (`SREAGENT_CLIENT_SECRET`, `SREAGENT_CLIENT_CERTIFICATE`,
`SREAGENT_CLIENT_CERTIFICATE_PASSWORD`, or their `ARM_*` fallbacks) rather
than committing them to `.tf` files:

```terraform
# Legacy only; prefer use_oidc or use_msi instead.
provider "sreagent" {
  endpoint  = var.sre_agent_endpoint
  tenant_id = var.tenant_id
  client_id = var.client_id
  # Supply SREAGENT_CLIENT_CERTIFICATE (and optional password) or
  # SREAGENT_CLIENT_SECRET via environment variables.
}
```

### Authentication Precedence

When multiple authentication options are configured or available in the
environment, the provider selects a credential in this order:

1. Managed Identity (`use_msi`)
2. OpenID Connect (`use_oidc`)
3. Azure Developer CLI (`use_dev_cli`)
4. Azure CLI (`use_cli`, default when no other method is configured)
5. Client Certificate (`client_certificate`)
6. Client Secret (`client_secret`)

Environment variables prefixed with `SREAGENT_*` take precedence over `ARM_*`
fallbacks. Explicit HCL attributes take precedence over environment variables.

## Separating Control-Plane and Data-Plane Root Modules

Do not configure `provider "sreagent"` from an SRE Agent resource declared in
the same Terraform root module. Terraform requires provider configuration
attributes to be known during planning. Referencing a newly created agent in
the same root module fails on the first apply, which forces manual two-step
workflows instead of repeatable CI/CD.

Instead, split control-plane provisioning and data-plane configuration into
two separate root modules:

1. **Control-plane root module:** Create the `Microsoft.App/agents` resource
   and grant the deployment principal the `SRE Agent Administrator` role.
   Export the agent's `id` and endpoint as module outputs.
2. **Data-plane root module (`sreagent`):** Pass the exported endpoint or ARM
   resource ID via variables or remote state into `provider "sreagent"`.

### Control Plane Today: AzAPI

The AzureRM provider does not have an SRE Agent resource yet. Until
`azurerm_sre_agent`
([hashicorp/terraform-provider-azurerm#33823](https://github.com/hashicorp/terraform-provider-azurerm/pull/33823))
ships in an AzureRM release, create the agent with the
[AzAPI provider](https://registry.terraform.io/providers/Azure/azapi/latest)
and the stable `Microsoft.App/agents@2026-07-01` API. The
[AzAPI SRE Agent example](https://github.com/Azure/terraform-provider-azapi/tree/main/examples/Microsoft.App_agents%402026-07-01)
shows a complete configuration, including VNet and sandbox settings.

```terraform
resource "azapi_resource" "sre_agent" {
  type      = "Microsoft.App/agents@2026-07-01"
  name      = "contoso-sre-agent"
  parent_id = azapi_resource.resource_group.id
  location  = "eastus2"

  identity {
    type         = "SystemAssigned, UserAssigned"
    identity_ids = [azapi_resource.agent_identity.id]
  }

  body = {
    properties = {
      actionConfiguration = {
        accessLevel = "Low"
        identity    = azapi_resource.agent_identity.id
        mode        = "Review"
      }
      defaultModel = {
        name     = "Automatic"
        provider = "MicrosoftFoundry"
      }
      incidentManagementConfiguration = {
        type           = "AzMonitor"
        connectionName = "azmonitor"
      }
      knowledgeGraphConfiguration = {
        identity         = azapi_resource.agent_identity.id
        managedResources = [azapi_resource.resource_group.id]
      }
    }
  }

  response_export_values = ["properties.agentEndpoint"]
}

output "sre_agent_id" {
  value = azapi_resource.sre_agent.id
}

output "sre_agent_endpoint" {
  value = azapi_resource.sre_agent.output.properties.agentEndpoint
}
```

Grant the deployment principal the `SRE Agent Administrator` role on the
agent (for example with `azurerm_role_assignment`). Creating the agent does
not create data-plane RBAC assignments.

After `azurerm_sre_agent` ships, it becomes the recommended control-plane
resource. The two-root-module split and the data-plane configuration below
stay the same.

### Connectors

This provider manages two kinds of agent connector: MCP servers
(`sreagent_mcp_server`) and uploaded knowledge files
(`sreagent_knowledge_file`). Create other connectors, such as Azure Data
Explorer, in the control-plane root module with AzAPI and the
`Microsoft.App/agents/connectors` resource type. Pass the connector name to
data-plane resources that refer to it, such as `sreagent_kusto_tool`.

### Data-Plane Root Module

```terraform
variable "sre_agent_resource_id" {
  type        = string
  description = "ARM resource ID exported from the control-plane root module."
}

provider "sreagent" {
  agent_resource_id = var.sre_agent_resource_id
  use_oidc          = true
}

# Read the resolved data-plane endpoint if other resources or outputs need it.
data "sreagent_client_config" "current" {}
```

## Preview Resources and Data Sources

Resources and data sources that manage preview Azure SRE Agent capabilities
(such as `sreagent_a2a_incoming_connection` and
`sreagent_a2a_outgoing_connection`) are disabled by default. Set
`preview = true` in the `provider "sreagent"` block or set
`SREAGENT_PREVIEW=true` in the environment to opt in. Preview schemas may
change before general availability.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `agent_name` (String) Azure SRE Agent resource name (`Microsoft.App/agents`), used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_AGENT_NAME`.
- `agent_resource_id` (String) Full Azure Resource Manager ID of the SRE Agent (`/subscriptions/<subscription_id>/resourceGroups/<resource_group_name>/providers/Microsoft.App/agents/<agent_name>`, for example exported from a separate control-plane root module), used for ARM endpoint discovery when `endpoint` is omitted. Can also be set with `SREAGENT_AGENT_RESOURCE_ID`.
- `azure_devops_service_connection_id` (String) Azure DevOps Pipelines service connection ID used with OIDC workload identity federation. Can also be set with `SREAGENT_ADO_PIPELINE_SERVICE_CONNECTION_ID` or `ARM_ADO_PIPELINE_SERVICE_CONNECTION_ID`.
- `client_certificate` (String, Sensitive) PEM certificate and key, base64-encoded PKCS#12/PEM payload, or path to a certificate file for service principal authentication. Can also be set with `SREAGENT_CLIENT_CERTIFICATE` or `ARM_CLIENT_CERTIFICATE`.
- `client_certificate_password` (String, Sensitive) Password used to decrypt `client_certificate` when encrypted. Can also be set with `SREAGENT_CLIENT_CERTIFICATE_PASSWORD` or `ARM_CLIENT_CERTIFICATE_PASSWORD`.
- `client_id` (String) Microsoft Entra application (client) ID or user-assigned managed identity client ID. Can also be set with `SREAGENT_CLIENT_ID` or `ARM_CLIENT_ID`.
- `client_secret` (String, Sensitive) Client secret for service principal authentication. Can also be set with `SREAGENT_CLIENT_SECRET` or `ARM_CLIENT_SECRET`.
- `endpoint` (String) Base URL of the SRE Agent data-plane endpoint (for example `https://<agent>.azuresre.ai`, or an `endpoint` output exported from a separate control-plane root module). Can also be set with `SREAGENT_ENDPOINT`. Omit to discover the endpoint from Azure Resource Manager using `agent_resource_id` or `subscription_id`, `resource_group_name`, and `agent_name`.
- `oidc_request_token` (String, Sensitive) Bearer token used to request an OIDC ID token from `oidc_request_url`. Can also be set with `SREAGENT_OIDC_REQUEST_TOKEN`, `ARM_OIDC_REQUEST_TOKEN`, `ACTIONS_ID_TOKEN_REQUEST_TOKEN`, or `SYSTEM_ACCESSTOKEN`.
- `oidc_request_url` (String) URL of the OIDC token endpoint (for example GitHub Actions or Azure DevOps Pipelines). Can also be set with `SREAGENT_OIDC_REQUEST_URL`, `ARM_OIDC_REQUEST_URL`, `ACTIONS_ID_TOKEN_REQUEST_URL`, or `SYSTEM_OIDCREQUESTURI`.
- `oidc_token` (String, Sensitive) Inline OIDC ID token for federated authentication. Can also be set with `SREAGENT_OIDC_TOKEN` or `ARM_OIDC_TOKEN`.
- `oidc_token_file_path` (String) Path to a file containing an OIDC ID token for federated authentication. Can also be set with `SREAGENT_OIDC_TOKEN_FILE_PATH` or `ARM_OIDC_TOKEN_FILE_PATH`.
- `preview` (Boolean) Enable preview resources and data sources. Defaults to `false`. Can also be set with the `SREAGENT_PREVIEW` environment variable.
- `resource_group_name` (String) Azure resource group name containing the SRE Agent resource, used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_RESOURCE_GROUP_NAME`.
- `subscription_id` (String) Azure subscription ID containing the SRE Agent resource, used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_SUBSCRIPTION_ID` or `ARM_SUBSCRIPTION_ID`.
- `tenant_id` (String) Microsoft Entra tenant ID. Can also be set with `SREAGENT_TENANT_ID` or `ARM_TENANT_ID`.
- `timeout` (String) Default HTTP client timeout as a Go duration string (for example `30s` or `2m`). Defaults to `30s`. Can also be set with `SREAGENT_TIMEOUT`.
- `token_scope` (String) Optional Microsoft Entra OAuth2 scope override for data-plane API tokens. Defaults to `https://azuresre.dev/.default`. Can also be set with `SREAGENT_TOKEN_SCOPE`.
- `use_cli` (Boolean) Enable Azure CLI (`az`) authentication. Enabled by default when no other authentication method is configured. Can also be set with `SREAGENT_USE_CLI` or `ARM_USE_CLI`.
- `use_dev_cli` (Boolean) Enable Azure Developer CLI (`azd`) authentication. Can also be set with `SREAGENT_USE_DEV_CLI` or `ARM_USE_DEV_CLI`.
- `use_msi` (Boolean) Enable Azure Managed Identity authentication. Can also be set with `SREAGENT_USE_MSI` or `ARM_USE_MSI`.
- `use_oidc` (Boolean) Enable OpenID Connect (OIDC) federated authentication. Can also be set with `SREAGENT_USE_OIDC` or `ARM_USE_OIDC`.
