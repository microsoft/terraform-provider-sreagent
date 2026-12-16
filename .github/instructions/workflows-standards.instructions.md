---
applyTo: ".github/workflows/**"
---

# GitHub Actions Workflow Standards

- Pin every action to a full 40-character commit SHA with a version comment
  (for example `uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1`).
- Set top-level `permissions: { contents: read }` and add write scopes only on
  the specific job that requires them.
- Pass `persist-credentials: false` to every `actions/checkout` step.
- Set `cache: false` on `actions/setup-go` in release and artifact jobs to
  prevent cache poisoning (enforced by `zizmor`).
- Pin installed Go CLI tools (such as `govulncheck@v1.11.0`) to an explicit
  version tag instead of `@latest`, and cover both root and `tools/`.
