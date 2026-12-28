---
applyTo: "internal/provider/client/**"
---

# SRE Agent Client Standards

This file covers HTTP transport, API contract verification, and error handling
inside `internal/provider/client/`.

## API References

- **ARM control-plane REST spec (`2026-07-01`):**
  [sreagent.json](https://github.com/Azure/azure-rest-api-specs/blob/main/specification/app/resource-manager/Microsoft.App/SreAgent/stable/2026-07-01/sreagent.json)
  defines `Microsoft.App/agents` endpoint discovery.
- **Public SRE Agent API reference:**
  [Azure SRE Agent API reference](https://learn.microsoft.com/azure/sre-agent/api-reference)
  documents public API endpoints and schemas.

## Live-Probe Rules

Verify data-plane routes against a dev SRE Agent instance before finalizing
client structs or serialization rules:

- Live server responses win whenever they disagree with specs or docs.
- Run read-only `GET` requests anytime to confirm payloads, defaults, and
  casing.
- For write probes (`PUT` and `DELETE`), use a dev agent only, prefix object
  names with `tfprobe-`, and delete every probe object immediately afterward.
- Log HTTP method, path, status code, and `x-ms-request-id` via `tflog.Debug`
  without logging tokens or request/response bodies.
- When reporting an upstream server bug, include the HTTP method, path, status
  code, response body, and `x-ms-request-id`.

## Transport Invariants

- **HTML before HTTP 404:** Classify any `text/html` content type or body
  starting with `<!DOCTYPE` or `<html` as `ErrRouteUnavailable` before checking
  HTTP `404`. Never return `ErrNotFound` for an HTML response.
- **Empty 404 from a stopped agent:** A stopped or starting agent answers every
  request with an empty HTTP `404`. `doRawURL` returns `ErrAgentUnavailable`
  unless the agent answers `waitUntilAvailable`. Send every request through
  `doRawURL` so this check applies.
- **Loopback-only cleartext HTTP:** Reject `http://` endpoints unless the host
  is `localhost`, `127.0.0.1`, or `::1`.
- **Use `extensionClient[P]`:** Standard named `{name, type, properties}`
  routes must use `extensionClient[P]` so `Create` runs a pre-flight `GET`
  before `PUT` and `Update` preserves unmodeled server keys via read-modify-write
  while excluding ownership and read-only metadata.
- **Same-origin pagination:** Follow `nextLink` only on the same scheme and
  host, reject pagination loops, and cap page counts.
- **Strict list and body checks:** Reject empty HTTP `200` `GET` bodies and
  reject list objects containing neither `value` nor `values`.
