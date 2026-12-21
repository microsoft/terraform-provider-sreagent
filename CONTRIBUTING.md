# Contributing

This project welcomes contributions and suggestions. Most contributions require
you to agree to a Contributor License Agreement (CLA) declaring that you have
the right to, and actually do, grant us the rights to use your contribution. For
details, visit [https://cla.opensource.microsoft.com](https://cla.opensource.microsoft.com).

When you submit a pull request, a CLA bot will automatically determine whether
you need to provide a CLA and decorate the PR appropriately (for example, status
check or comment). Follow the instructions provided by the bot. You only need to
do this once across all repositories using the Microsoft CLA.

This project has adopted the
[Microsoft Open Source Code of Conduct](https://opensource.microsoft.com/codeofconduct/).
For more information see the
[Code of Conduct FAQ](https://opensource.microsoft.com/codeofconduct/faq/) or
contact [opencode@microsoft.com](mailto:opencode@microsoft.com) with any
additional questions or comments.

## Development Workflow

1. Fork and clone the repository.
2. Make changes following the schema and CRUD rules in [REVIEW.md](REVIEW.md).
   To start a new named resource, run
   `go run -C tools ./cmd/providertool scaffold -name <snake_name> -path </api/v2/...> -wire-type <WireType>`.
3. Add MIT license headers to all new Go files (`// Copyright Microsoft Corporation 2026`
   and `// SPDX-License-Identifier: MIT`).
4. Optional: install the repo-local Git `pre-push` hook to catch formatting,
   license, hygiene, and vulnerability issues before pushing:
   - `go run -C tools ./cmd/providertool install-hooks`
5. Run the full verification gate before opening a PR:
   - `go run -C tools ./cmd/providertool check`
   - Pass `-fix` to format Go/Terraform files and accept regenerated docs.
   - Pass `-deps` to run `govulncheck` (root and `tools/`) and check direct
     module updates.
   - Pass `-quick` while iterating for a faster subset that skips Terraform
     CLI-driven service tests, docs, and example validation.
   - Pass `-nocache` to bypass the Go test cache, or `-p N` to change how many
     test packages run at once (default 4).
   - Run `go run -C tools ./cmd/providertool test-cli` to run only the
     Terraform CLI-driven service tests. CI shards them with `-shard k/n`.
   - Pull request CI runs only what the changed files need: the full gate for
     code, `check -docs` for `docs/`, `templates/`, and `examples/`, and
     `check -static` for Markdown and other text.
6. Ensure `git diff docs/` is clean after running doc generation.
7. Add a changelog fragment for user-visible changes (see below). CI does not
   require one yet, but release notes are built only from fragments.

## Changelog Fragments

Each pull request that changes provider behavior adds one Markdown file under
`.changes/unreleased/`. Name it with lowercase letters, digits, and hyphens,
for example `.changes/unreleased/skill-tool-order.md`:

```md
---
kind: bug
resource: sreagent_skill
---
Keep the order of `tools` stable across reads.
```

- `kind` is required and is one of `breaking`, `feature`, `bug`, `docs`, or
  `internal`.
- `resource` is optional and names the affected `sreagent_*` resource or data
  source.
- The body is one or two sentences written for provider users.

`providertool check -static` validates every fragment. To preview release
notes, run `go run -C tools ./cmd/providertool changelog -version vX.Y.Z`.

## Schema Compatibility

`providertool check` compares the provider schema with `schema/baseline.json`,
which records the schema of the last release. The check fails on these
changes: a removed resource, data source, or attribute; a new attribute type
or nesting mode; an optional attribute that becomes required; a new required
attribute; and a configurable attribute that becomes computed only. Plan
modifiers do not appear in
the schema JSON, so the check cannot detect a new `RequiresReplace`.

When a breaking change is intended, add an entry with a reason to
`schema/exceptions.json`:

```json
[
  {
    "finding": "removed-attribute: resource.sreagent_skill.legacy",
    "reason": "Deprecated in v0.2.0 and removed in v0.3.0."
  }
]
```

The check also fails on an exception that no longer matches a finding, so
refresh the baseline and remove stale entries after each release.

## Acceptance Tests

Acceptance tests (`TestAcc_*`) create real objects on an SRE Agent. Run them
only against a dedicated test agent:

```sh
TF_ACC=1 SREAGENT_ENDPOINT=<endpoint> go test -count=1 -timeout 60m -run '^TestAcc' ./internal/services/...
```

Name test objects with the `tfacc-` prefix and a random suffix from
`acctest.RandString`, and call `resource.ParallelTest` unless the test
changes agent-wide state such as `sreagent_agent_settings`. To list leftover
`tfacc-` and `tfprobe-` objects, run
`go run -C tools ./cmd/providertool sweep -endpoint <endpoint>`, and add
`-apply` to delete them. The sweeper never reads `SREAGENT_ENDPOINT`, so it
cannot target an agent by accident.
