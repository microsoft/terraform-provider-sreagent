---
applyTo: "internal/services/**"
---

# SRE Agent Resource Standards

This file records design guidance specific to `internal/services/<resource>/`.
Mechanical checks (schema descriptions, `RequiresReplace` on `name`, import
validation, `Configure` type safety, data-source parity, and `net/http`
isolation) are enforced by `go run -C tools ./cmd/providertool check` and
`internal/provider/conformance_test.go`.

## Scaffolding New Resources

Start new named `{name, type, properties}` resources with the built-in
scaffolder so file layout, license headers, and helpers match the repository:

```sh
go run -C tools ./cmd/providertool scaffold \
  -name <snake_name> \
  -path /api/v2/extendedAgent/<collection> \
  -wire-type <WireType>
```

## Azure CLI (`az sre`) Parity

Align attribute names, defaults, and clear semantics with the
[Azure CLI (`az sre`) extension](https://learn.microsoft.com/azure/sre-agent/get-started-cli).
Resources created via `az sre` should import into Terraform with zero diff, and
resources created via Terraform should read cleanly in `az sre`.

## Keep It Simple

Keep `schema.go`, `model.go`, and CRUD handlers explicit and small. Avoid
speculative abstractions; extract shared helpers only after proven duplication
across multiple resources.

## Shared Internal Helpers

- `internal/provider/client/`: Use `extensionClient[P]` (`Create`, `Update`,
  `Get`, `List`, `Delete`) and embed `OwnershipFields` into extension property
  structs.
- `internal/providerdata/`: Use `ClientFromProviderData` in `Configure` and the
  external-ownership helpers (`HandleExternalOwnershipRead`,
  `CheckExternalOwnershipModifyPlan`, `SkipDeleteIfExternallyOwned`) across
  every resource.
- `internal/validators/`: Use `validators.ExtensionName` and
  `validators.NonBlankString`.
- `internal/tfconv/`: Use shared set (`StringSetToSorted`, `StringSetFromAPI`)
  and scalar (`Optional*Ptr`, `ClearableStringPtr`, `Normalize*`, `NilIfEmpty`,
  `PreserveCaseName`) helpers.

## API Versioning

- Pin ARM and data-plane API versions as constants in
  `internal/provider/client/`. Do not expose `api_version` as an HCL attribute.
- Keep standard `sreagent_<name>` resources on GA routes. Gate preview
  resources and data sources behind provider-level `preview = true`
  (`SREAGENT_PREVIEW=true`) using `providerdata.RequirePreview` /
  `providerdata.RequirePreviewDataSource`, and mark their docs with a Preview
  callout.

## SRE Agent Data-Plane Mapping

- **Constant defaults vs server-computed values:** Use static `Default`
  (`stringdefault`, `int64default`, `booldefault`) when the server default is a
  documented constant. Reserve `UseStateForUnknown()` for genuinely
  server-computed values (`start_time`, `created_at`, `created_by`,
  `trigger_url`, `trigger_enabled`, and subagent runtime-defaulted booleans).
- **External ownership on all resources:** In `Read`, warn and write
  `external_owner` into private state while preserving prior state. In
  `ModifyPlan`, reject modifying plans while allowing destroy. In `Delete`,
  skip the remote `DELETE` call when `external_owner` is set.
- **Case-preserving names:** On case-insensitive routes (`skill`, `subagent`,
  `hook`, `scheduled_task`), preserve `prior.Name` via `tfconv.PreserveCaseName`
  when `strings.EqualFold(env.Name, prior.Name)`.
- **Companion data source:** Provide one singular companion data source per
  resource (`data.sreagent_<name>`) exposing all non-write-only resource
  attributes. Do not add plural list data sources unless a clear Terraform
  use case requires unfiltered enumeration.
- **Keyed collections:** Model keyed nested collections (such as bundled files
  or named tool parameters) as `MapAttribute` or `MapNestedAttribute` rather
  than sets or lists so reordering produces no diff and single-item edits stay
  keyed. Reserve `ListNestedAttribute` for collections whose order is
  semantically significant (such as lifecycle hooks) or that lack a natural key.
- **Inline file content:** Keep bundled files inline as a `map(string)` keyed
  by relative POSIX path so users load disk files with Terraform's
  `file("${path.module}/...")` function.
