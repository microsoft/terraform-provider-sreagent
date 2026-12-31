# Copilot Instructions: Terraform Provider for Azure SRE Agent

This repository builds the Terraform provider
`registry.terraform.io/microsoft/sreagent` in Go using Terraform Plugin
Framework (protocol v6) and Microsoft Entra ID (`azidentity`).

## Sources of Truth

When sources disagree, follow this order:

1. **Live API:** Real HTTP responses from a target SRE Agent instance win over
   any document, comment, or schema.
2. **Resource contract specs:** `spec/resources/README.md` (shared behaviors)
   and `spec/resources/<name>.md` (per-resource wire shape and schema).
3. **ARM REST spec (`2026-07-01`):** Public control-plane spec linked in
   `internal/provider/client/arm.go` for `Microsoft.App/agents` endpoint
   discovery only. No public OpenAPI spec covers `/api/v2/...` data-plane
   routes.

## Probe the Live API

When working on data-plane behavior, verify against a dev SRE Agent instance
rather than guessing:

- Run read-only `GET` requests anytime to confirm payloads, defaults, casing,
  and error responses.
- For write probes (`PUT` and `DELETE`), use a dev agent only, prefix test
  object names with `tfprobe-`, and delete every probe object immediately after
  testing.
- When the live server disagrees with documented expectations or returns a
  server bug, draft an upstream bug note containing HTTP method, path, status
  code, response body, and `x-ms-request-id`.

## HashiCorp Terraform Agent Skills

Use HashiCorp's official skills for general Plugin Framework, docs, style, and
testing patterns. Install them for your user account instead of vendoring them
here (this repository is MIT-licensed and `hashicorp/agent-skills` is MPL-2.0).
The commands need GitHub CLI 2.90.0 or later and do not use npm:

```sh
gh skill install hashicorp/agent-skills provider-resources --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
gh skill install hashicorp/agent-skills provider-configuration --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
gh skill install hashicorp/agent-skills provider-test-patterns --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
gh skill install hashicorp/agent-skills provider-docs --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
gh skill install hashicorp/agent-skills run-acceptance-tests --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
gh skill install hashicorp/agent-skills terraform-style-guide --agent github-copilot --scope user --pin 5e30fa5c867ba6777c37e4206babfd08049c396f
```

Before changing a pin, preview the exact commit you plan to install:
`gh skill preview hashicorp/agent-skills <skill>@<candidate-sha>`.
If a skill conflicts with this repository's instructions, follow the repository.

## Verification Gate

Run the single deterministic Go CLI before finishing any change:

```sh
go run -C tools ./cmd/providertool check
```

Pass `-fix` to format Go and Terraform files and accept regenerated docs. Pass
`-deps` to run `govulncheck` (both root and `tools/`) and inspect direct module
updates. `make check` calls the same command. On pull requests, CI runs only
what the changed files need:

- Code: the full gate, with the Terraform CLI-driven service tests split
  across two `test-cli` jobs.
- Only `docs/`, `templates/`, or `examples/`: `check -docs`.
- Markdown and other text: `check -static`.

Pushes to `main`, the nightly schedule, and manual runs always run the full
gate. CodeQL skips analysis when no Go files change. CI also
runs `goreleaser check`, `govulncheck` on both modules,
`dependency-review-action`, and `zizmor`. The
gate enforces formatting, MIT SPDX headers, `LICENSE` MIT detection,
`.goreleaser.yml` checksum filtering, public hygiene, documentation style,
`go.mod` tidiness (root and `tools/`), `go build`, `go vet`, and
`golangci-lint` (root and `tools/`, including `depguard`). It also runs unit
and conformance tests, `terraform fmt`, `tfplugindocs` drift checks, and
`terraform validate` across `examples/`. The full gate also compares the
provider schema with `schema/baseline.json` (`providertool schema-diff`), and
the static checks validate changelog fragments in `.changes/unreleased/`.
Pull requests that modify `main.go` or `internal/` must include a
`.changes/unreleased/<name>.md` fragment (or carry the `no-changelog` label);
CI fails otherwise. After each published release, `.github/workflows/post-release.yml`
pushes a `chore/post-release-<tag>` branch with the refreshed
`schema/baseline.json` and batched `.changes/<tag>.md`.

For the inner loop, run `go run -C tools ./cmd/providertool check -quick`
(`make check-quick`). It runs the static checks, `go build`, `go vet`,
`golangci-lint`, and tests for packages that do not drive the Terraform CLI
concurrently, and skips service tests, docs, and example validation. Run the
full `check` before finishing a change. Local runs reuse the Go test cache;
pass `-nocache` to force every test to run. `-p` sets how many test packages
run at once (default 4) to bound memory use. `-race` race-tests packages that
do not drive the Terraform CLI, and `-race-all` race-tests every package.
`-skip-cli-tests` skips the Terraform CLI-driven packages, which
`providertool test-cli [-shard k/n]` runs on their own.

To install optional repo-local Git `pre-push` hooks (fast format, license,
hygiene, tidy, vet, and `govulncheck` checks before pushing), run
`go run -C tools ./cmd/providertool install-hooks`.

To scaffold a new named resource, run
`go run -C tools ./cmd/providertool scaffold -name <snake_name> -path </api/v2/...> -wire-type <WireType>`.
To print a local `dev_overrides` config snippet, run
`go run -C tools ./cmd/providertool dev-overrides -build`.

Live acceptance tests require `TF_ACC=1` and either `SREAGENT_ENDPOINT` or ARM
discovery variables (`SREAGENT_SUBSCRIPTION_ID`, `SREAGENT_RESOURCE_GROUP_NAME`,
`SREAGENT_AGENT_NAME`).

## Provider Invariants

Keep these invariants intact; everything else in layout, helpers, and tests is
engineering judgment:

1. **HTTP stays in `internal/provider/client/`.** Service packages call typed
   `*client.Client` methods and never import `net/http` outside tests.
2. **HTML before HTTP 404.** Classify `text/html` or `<!DOCTYPE`/`<html`
   responses as `ErrRouteUnavailable` before checking for HTTP 404. Never drop
   Terraform state on an HTML response, or on the empty HTTP 404 that a stopped
   or starting agent returns (`ErrAgentUnavailable`).
3. **Pre-flight GET on Create, preserve unmodeled keys on Update.** `Create`
   checks `GET` before `PUT` and fails with an import hint if the object
   exists. `Update` reads raw `properties` first and keeps unmodeled server
   keys, excluding ownership and read-only metadata.
4. **External-ownership guard on all resources.** Every resource uses
   `internal/providerdata/ownership.go`. When ownership markers are present,
   `Read` warns and writes `external_owner` into private state, `ModifyPlan`
   blocks modifying plans, and `Delete` skips the remote `DELETE` call.
5. **Loopback-only cleartext HTTP.** Reject `http://` endpoints unless the host
   is `localhost`, `127.0.0.1`, or `::1`.
6. **Configuration precedence and defaults.** Resolve settings in order: HCL
   attribute, `SREAGENT_*` variable, then `ARM_*` fallback. Default to Azure
   Public Cloud (`https://management.azure.com` and
   `https://azuresre.dev/.default`).

## Scoped Instructions

- `.github/instructions/client-standards.instructions.md` for
  `internal/provider/client/**`
- `.github/instructions/docs-style.instructions.md` for `**/*.md`
- `.github/instructions/examples-standards.instructions.md` for `examples/**`
- `.github/instructions/resource-standards.instructions.md` for
  `internal/services/**`
- `.github/instructions/spec-standards.instructions.md` for `spec/**`
- `.github/instructions/testing-standards.instructions.md` for `**/*_test.go`
- `.github/instructions/tools-standards.instructions.md` for `tools/**`
- `.github/instructions/workflows-standards.instructions.md` for
  `.github/workflows/**`

## Repo Skills and Agents

- `.github/skills/add-sreagent-resource/SKILL.md` for adding new resources
- `.github/skills/release-provider/SKILL.md` for cutting releases
- `.github/agents/provider-reviewer.agent.md` for read-only invariant review
