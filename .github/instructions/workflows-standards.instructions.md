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
  prevent cache poisoning (enforced by `zizmor`). Non-publishing jobs, such as
  the `test.yml` check job, may keep the default Go cache. `zizmor` treats any
  job that uses a publisher action (for example `goreleaser/goreleaser-action`,
  even with `args: check`) as publishing, so run those steps in a separate job
  with `cache: false`.
- Pass `-nocache` to `providertool check` and `providertool test-cli` in CI so
  a restored Go build cache never replays cached test results. When several
  jobs restore the setup-go cache, give jobs that build different packages
  their own `cache-dependency-path` so they do not share one cache entry.
- When a pull request tier skips a job in `test.yml`, keep the `CI Summary`
  job's `needs` list and result table in sync with the gated jobs.
- Pin installed Go CLI tools (such as `govulncheck@v1.11.0`) to an explicit
  version tag instead of `@latest`, and cover both root and `tools/`.
