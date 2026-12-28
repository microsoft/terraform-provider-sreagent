# Pull Request Review Checklist

Check these items before merging changes to schemas, authentication, client
code, or resource CRUD handlers.

## Automated Gate

1. **`go run -C tools ./cmd/providertool check` passes.** It checks `gofmt`,
   MIT SPDX headers on `.go` files, documentation style, and `go mod tidy`
   (root and `tools/`). It also runs `go build`, `go vet`, `golangci-lint`
   (including `depguard` blocking SDKv2 and `net/http` inside
   `internal/services/`), unit and conformance tests, `terraform fmt`,
   `tfplugindocs` validation, and `terraform validate` across `examples/`.

## Schema and State Compatibility

2. **Avoid silent breaking schema changes.** Do not rename, remove, or change
   the type of an existing attribute without a planned major version and
   migration note.
3. **Guard Required and RequiresReplace changes.** Making an `Optional` field
   `Required` breaks existing configs. Adding `RequiresReplace` to a mutable
   attribute causes destroy-and-recreate plans.
4. **Pin API versions in client code.** Keep ARM and data-plane API versions as
   constants in `internal/provider/client/`, not as user-configurable HCL
   attributes. Verify version bumps with live `TF_ACC=1` tests.

## SRE Agent Data-Plane Safety

5. **Check HTML before HTTP 404.** Treat any `text/html` or `<!DOCTYPE`/`<html`
   response as `ErrRouteUnavailable`, even on HTTP `404`. Never drop state on an
   HTML response.
6. **Pre-flight GET on Create, preserve unmodeled keys on Update.** `Create`
   must check `GET` before `PUT` and fail with an import hint if the resource
   exists. `Update` must preserve unmodeled server properties while excluding
   read-only and ownership keys.
7. **Confirm a resource is missing before removing it from state.** A JSON
   404 lets `Read` call `resp.State.RemoveResource(ctx)` and `Delete` report
   success. An empty 404 can come from a stopped or starting agent. Keep
   state until the client can confirm that the resource is gone.
8. **Protect externally owned resources across all resource types.** On every
   resource, check ownership markers (`sourcePluginInstallation`,
   `workspacePath`, `sourceCodeRepo`, and `isBuiltIn`/`isSystem` on subagents).
   When any marker is populated, `Read` warns and stores `external_owner` in
   private state. During planning, `ModifyPlan` refuses modifying plans. During
   destroy, `Delete` skips the remote `DELETE` call so users can remove the
   object from state.
9. **Enforce HTTPS outside loopback.** Reject cleartext `http://` endpoints
   unless the host is `localhost`, `127.0.0.1`, or `::1`.
10. **Check unknowns in Configure.** Call `.IsUnknown()` before reading provider
    attributes.

## Secrets and Logging

11. **Mark secrets sensitive.** Set `Sensitive: true` on credentials, tokens,
    and certificate passwords. Use Terraform 1.11+ write-only `_wo` attributes
    for new ephemeral resource secrets.
12. **Keep secrets out of logs.** Never place bearer tokens, client secrets,
    certificates, or request/response bodies in diagnostics or `tflog` fields.
    Log method, path, HTTP status, and `x-ms-request-id` only.

## Customer HCL Ergonomics

13. **Absorb API quirks in Go and pick the right default mechanism.** Handle
    data-plane quirks inside provider code rather than forcing workarounds in
    HCL. Use static `Default` (`stringdefault`, `int64default`, `booldefault`)
    when the server default is a documented constant, and reserve
    `Optional` + `Computed` with `UseStateForUnknown()` for genuinely
    server-computed values (such as timestamps, creator IDs, or generated URLs).
14. **Prefer native Terraform idioms.** Rely on built-in HCL features such as
    `file("${path.module}/...")`, `lifecycle { prevent_destroy = true }`, and
    `ARM_*` environment variable fallbacks instead of custom provider hooks or
    wrapper flags.
15. **Keep plans empty without `ignore_changes`.** Normal usage must produce an
    empty second plan and a clean `terraform import` without requiring users to
    suppress diffs with `lifecycle { ignore_changes = [...] }`.
16. **Return actionable diagnostics.** Report exact remediation steps, such as
    a ready-to-run `terraform import` command or the allowed identifier format,
    and surface `x-ms-request-id` on API errors.
17. **Keep `examples/` copy-paste runnable.** Use realistic SRE Agent names,
    tools, and instructions in every example so users can copy a snippet and
    apply it directly after setting their endpoint or ARM coordinates.
