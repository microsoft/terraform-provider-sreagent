# Terraform Provider for Azure SRE Agent

Terraform provider (`registry.terraform.io/microsoft/sreagent`) for managing
Azure SRE Agent data-plane resources using Terraform Plugin Framework
(protocol v6).

## Resources

Every resource has a companion singular data source in [docs/](docs/), plus
[`data.sreagent_client_config`](docs/data-sources/client_config.md) for
reading resolved provider configuration metadata such as the effective
data-plane endpoint:

- [`sreagent_a2a_incoming_connection`](docs/resources/a2a_incoming_connection.md) (Preview): Manages an approved incoming Agent-to-Agent (A2A) Microsoft Entra caller principal and handler binding. Requires `preview = true` in the provider block.
- [`sreagent_a2a_outgoing_connection`](docs/resources/a2a_outgoing_connection.md) (Preview): Manages an outgoing Agent-to-Agent (A2A) peer Agent Card connection authenticated with managed identity. Requires `preview = true` in the provider block.
- [`sreagent_agent_settings`](docs/resources/agent_settings.md): Manages the singleton `default` global agent settings (custom instructions, tool permissions, approval expiration, and tool/skill status overrides).
- [`sreagent_azure_devops_auth`](docs/resources/azure_devops_auth.md): Manages Azure DevOps organization authentication (Managed Identity with optional federated identity credentials, or write-only PAT).
- [`sreagent_azure_devops_settings`](docs/resources/azure_devops_settings.md): Turns groups of built-in Azure DevOps tools on or off for the whole agent.
- [`sreagent_builtin_agent`](docs/resources/builtin_agent.md): Manages the settings of an agent that ships with the product: custom instructions, and whether it can run on its own or as a subagent.
- [`sreagent_common_prompt`](docs/resources/common_prompt.md): Manages a named, reusable prompt snippet (`CommonPrompt`) referenced by subagents.
- [`sreagent_github_auth`](docs/resources/github_auth.md): Manages GitHub host, organization, or repository authentication (bring-your-own GitHub App with Azure Key Vault signing key, or write-only PAT).
- [`sreagent_gitlab_auth`](docs/resources/gitlab_auth.md): Manages the token the agent uses to read private repositories on GitLab.com.
- [`sreagent_hook`](docs/resources/hook.md): Manages a global agent lifecycle prompt or command hook.
- [`sreagent_http_trigger`](docs/resources/http_trigger.md): Manages an inbound Entra-authenticated webhook HTTP trigger.
- [`sreagent_knowledge_file`](docs/resources/knowledge_file.md): Uploads a knowledge file (`KnowledgeFile` connector) that the agent indexes for semantic search, from UTF-8 text or base64-encoded binary content.
- [`sreagent_kusto_tool`](docs/resources/kusto_tool.md): Manages a custom Azure Data Explorer (Kusto) query tool (`KustoTool`), its connector or cluster URI, database, KQL query, and parameters.
- [`sreagent_link_tool`](docs/resources/link_tool.md): Manages a custom URL template link tool (`LinkTool`) and its parameters.
- [`sreagent_mcp_server`](docs/resources/mcp_server.md): Manages connections to Model Context Protocol (MCP) servers.
- [`sreagent_plugin_installation`](docs/resources/plugin_installation.md): Installs and manages a plugin from a connected `sreagent_plugin_marketplace`, materializing imported skills, pinning `source_commit`, and controlling `auto_update`.
- [`sreagent_plugin_marketplace`](docs/resources/plugin_marketplace.md): Manages a connected Git plugin marketplace (`github` or `git-url`), description, owner metadata, and optional write-only PAT credentials.
- [`sreagent_python_tool`](docs/resources/python_tool.md): Manages a custom Python function tool (`PythonFunctionTool`), dependencies, timeout, and optional managed identity scopes.
- [`sreagent_repository`](docs/resources/repository.md): Manages a connected Git code repository (GitHub, Azure DevOps, or GitLab), branch, sparse checkout paths, skill auto-registration, and optional write-only package feed credentials.
- [`sreagent_response_plan`](docs/resources/response_plan.md): Manages an incident response plan (incident filter) and matching rules.
- [`sreagent_scheduled_task`](docs/resources/scheduled_task.md): Manages a cron-triggered scheduled task and its active or paused state.
- [`sreagent_skill`](docs/resources/skill.md): Manages a custom agent skill and inline supplementary files.
- [`sreagent_subagent`](docs/resources/subagent.md): Manages a custom subagent, its tools, hooks, and model overrides.
- [`sreagent_trusted_ca_certificate`](docs/resources/trusted_ca_certificate.md): Manages the private CA certificates that the agent workspace trusts for matching hosts.

The provider manages only MCP server and knowledge file connectors. See
[Connectors](docs/index.md#connectors) for the other kinds.

See [docs/index.md](docs/index.md) for provider configuration, ARM endpoint
discovery, and Microsoft Entra authentication options.

## Requirements

- [Go](https://go.dev/downloads) 1.27+ (matching `go.mod`)
- [Terraform](https://developer.hashicorp.com/terraform/downloads) 1.0+ (Terraform 1.11+ is required only when using `*_wo` write-only secret attributes)

## Building and Testing Locally

Build the provider binary in the repository root:

```powershell
go build -o terraform-provider-sreagent.exe .
.\terraform-provider-sreagent.exe -version
```

Run the full formatting, linting, documentation style, static check, unit test,
example validation, and doc verification gate:

```sh
go run -C tools ./cmd/providertool check
```

Pass `-fix` to apply formatting fixes and accept regenerated docs, or `-deps`
to run `govulncheck` and inspect direct dependency updates.

## Using Local `dev_overrides`

Print a `dev_overrides` snippet pointing Terraform at your local build without
editing `~/.terraformrc`:

```sh
go run -C tools ./cmd/providertool dev-overrides -build
```

Save the snippet to a temporary file (for example `dev.tfrc`), set
`TF_CLI_CONFIG_FILE`, and run Terraform directly. Skip `terraform init` while
`dev_overrides` is active:

```powershell
$env:TF_CLI_CONFIG_FILE = "C:\path\to\dev.tfrc"
terraform providers schema -json
terraform plan
```

## Generating Documentation

Docs in `docs/` are generated from schema descriptions, `templates/`, and
`examples/` with `tfplugindocs`:

```powershell
Push-Location tools
go generate ./...
Pop-Location
```

CI checks `git status --porcelain docs/` on every pull request and fails on
uncommitted or untracked doc drift.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md) and [REVIEW.md](REVIEW.md) before
opening a pull request.

This project has adopted the
[Microsoft Open Source Code of Conduct](https://opensource.microsoft.com/codeofconduct/).
See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) for details.

## Security

Please do not report security vulnerabilities through public GitHub issues.
Follow the reporting instructions in [SECURITY.md](SECURITY.md).

## License

Licensed under the [MIT License](LICENSE).

## Trademarks

This project may contain trademarks or logos for projects, products, or services. Authorized use of Microsoft
trademarks or logos is subject to and must follow
[Microsoft's Trademark & Brand Guidelines](https://www.microsoft.com/legal/intellectualproperty/trademarks/usage/general).
Use of Microsoft trademarks or logos in modified versions of this project must not cause confusion or imply Microsoft sponsorship.
Any use of third-party trademarks or logos are subject to those third-party's policies.
