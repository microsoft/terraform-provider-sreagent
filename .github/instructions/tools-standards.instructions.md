---
applyTo: "tools/**"
excludeAgent: "code-review"
---

# Tooling Standards (`tools/`)

`tools/` is a separate Go module containing `tfplugindocs` generation and the
`providertool` CLI.

- Write pure Go using the standard library (`os/exec`, `filepath`, `runtime`)
  so every command runs identically on Windows and Linux. Do not add PowerShell
  or Bash scripts or external runtimes.
- Keep `tools/go.mod` minimal and scan it with `govulncheck -C tools ./...`
  whenever dependencies change.
- Copilot hook subcommands (`pre-tool-hook`, `post-tool-hook`, `stop-hook`)
  must write a single JSON object to stdout, bound execution time, and never
  write prose to stdout.
- Run `go run -C tools ./cmd/providertool check -deps` after changing tooling;
  it runs `go vet`, `golangci-lint`, `go test`, and `govulncheck` on `tools/`.
- The public hygiene check also blocks maintainer-only terms listed in the
  untracked file `.git/info/hygiene-denylist` or the `PROVIDERTOOL_DENYLIST`
  variable (one term per line or comma separated). CI reads the variable from
  a repository secret. Never commit those terms, and never print a matched term.
- `check` flags: `-quick` runs the inner-loop subset with concurrent steps and
  buffered per-step output. It covers static checks, `go mod tidy -diff`,
  `go build`, `go vet`, `golangci-lint`, and cached tests for packages whose
  tests do not drive the Terraform CLI. `-nocache` adds `-count=1` and defaults
  to on when `CI=true`. `-p` sets `go test -p` (default 4; 0 uses the Go
  default). `-race` race-tests packages that do not drive the Terraform CLI,
  and `-race-all` race-tests every package. `-skip-cli-tests` skips the
  Terraform CLI-driven packages so CI can run them in parallel jobs. CI uses
  `-docs` for docs-only pull requests (steps marked `static` or `docs`) and
  `-static` for text-only pull requests (steps marked `static`).
- `test-cli` runs only the Terraform CLI-driven packages and accepts `-race`,
  `-nocache`, and `-p` like `check`. `-shard k/n` splits them across n jobs
  by test file size, the same way on every run.
- Mark new `check` steps `parallel` only when they do not write files that
  other steps read, and `fullOnly` when they are too slow for `-quick`. Mark
  them `static` when they need only Go and read text files, and `docs` when
  they check generated docs or examples.
- `schema-diff` compares `terraform providers schema -json` with
  `schema/baseline.json` and runs in the full `check` only. `-write -ref
  vX.Y.Z` refreshes the baseline from a tag. Reviewed breaking changes go in
  `schema/exceptions.json` with a reason.
- `changelog -version vX.Y.Z` assembles `.changes/unreleased/*.md` into release
  notes, and `-batch` writes `.changes/vX.Y.Z.md`. `check -static` validates
  the fragments.
- `acc-summary` reads `go test -json` on stdin, writes per-package counts to
  `$GITHUB_STEP_SUMMARY`, and fails when a test fails or no `TestAcc` test ran.
- `sweep` runs `internal/sweep/cmd`, which reuses the provider client. It
  needs an explicit `-endpoint`, lists only `tfacc-` and `tfprobe-` objects,
  and deletes them only with `-apply`.
