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
