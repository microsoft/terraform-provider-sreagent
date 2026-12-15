# Shared Resource Contract Behaviors

Every `sreagent_*` resource and companion data source in `spec/resources/`
inherits the shared transport, safety, and lifecycle behaviors listed here.
Per-resource specs record only resource-specific routes, payloads, schemas, and
observed server quirks.

## Shared Provider Behaviors (Unit-Tested)

- **Pre-flight GET on Create:** `extensionClient.Create` runs `GET` before
  `PUT`. If the object already exists, `Create` returns `ErrAlreadyExists` and
  the resource emits an attribute error with a `terraform import` command.
- **Unmodeled property preservation on Update:** `extensionClient.Update`
  fetches the current raw `properties` object before `PUT` and copies forward
  any unmodeled keys (such as portal-configured fields) while excluding
  ownership markers (`sourcePluginInstallation`, `workspacePath`,
  `sourceCodeRepo`, `isBuiltIn`, `isSystem`) and read-only server metadata
  (`createdAt`, `updatedAt`, `etag`).
- **HTML response guard:** Any response with a `text/html` content type or a
  body starting with `<!DOCTYPE` or `<html` returns `ErrRouteUnavailable`, even
  on HTTP `404`. `Read` returns an error and preserves Terraform state.
- **Confirmed JSON 404:** Only a non-HTML HTTP `404` on `Read` removes the
  resource from Terraform state (`resp.State.RemoveResource`). `Delete` treats
  HTTP `404` as idempotent success.
- **Empty HTTP 200 GET body:** `Get` rejects an empty or whitespace-only HTTP
  `200` body instead of decoding a blank object.
- **Strict List decoding and pagination:** `List` accepts a bare JSON array or
  an object containing `value` or `values` (explicitly erroring when an object
  has neither), follows same-origin `nextLink` up to 100 pages, and rejects
  pagination loops.
- **Import ID validation:** Every resource implements `ResourceWithImportState`
  and validates `req.ID` with the same `ExtensionName` rule as its `name`
  attribute before calling the API.
- **External-ownership guard:** On every resource, if ownership markers
  (`sourcePluginInstallation`, `workspacePath`, `sourceCodeRepo`, plus
  `isBuiltIn`/`isSystem` on subagents) are populated:
  - `Read` emits a warning, sets `external_owner` in private state, and
    preserves prior state.
  - `ModifyPlan` refuses modifying plans with an error directing the user to
    `terraform destroy` or `terraform state rm`, while allowing destroy plans.
  - `Delete` sees `external_owner` in private state, skips the remote `DELETE`
    call, emits a warning that the remote object was left intact, and removes
    the resource from Terraform state.
- **Gateway retries and transport safety:** Idempotent methods (`GET`, `PUT`,
  `DELETE`) retry HTTP `502`, `503`, and `504` (default backoff 5s, 10s, 20s);
  a retried `DELETE` receiving `404` succeeds. Cleartext `http://` endpoints
  are rejected outside loopback hosts (`localhost`, `127.0.0.1`, `::1`).
- **Request ID diagnostics:** Non-2xx `APIError` values capture and format
  `x-ms-request-id` and `x-ms-correlation-request-id`. Debug logs record
  method, path, HTTP status, and request IDs without tokens or bodies.
