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
