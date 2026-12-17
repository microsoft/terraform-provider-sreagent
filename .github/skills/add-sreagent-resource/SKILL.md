---
name: add-sreagent-resource
description: Procedure for adding a new Azure SRE Agent Terraform resource and companion data source.
---

# Add an SRE Agent Terraform Resource

1. Probe a dev SRE Agent instance to confirm `GET`, `PUT`, and `DELETE`
   routes, JSON casing, defaults, and error responses. Prefix write probes
   with `tfprobe-` and delete them after probing.
2. Scaffold the boilerplate:
   ```sh
   go run -C tools ./cmd/providertool scaffold -name <snake_name> -path </api/v2/...> -wire-type <WireType>
   ```
3. Fill in `spec/resources/<snake_name>.md` with verified routes, JSON shapes,
   attribute modifiers, and dated probe notes. Remove all `TODO:` markers.
4. Implement the client and service:
   - Keep HTTP code in `internal/provider/client/` (never import `net/http`
     under `internal/services/`).
   - Check `GET` before `PUT` on `Create`, preserve unmodeled server keys on
     `Update`, classify HTML before HTTP 404, and wire the external-ownership
     helpers (`HandleExternalOwnershipRead`,
     `CheckExternalOwnershipModifyPlan`, `SkipDeleteIfExternallyOwned`).
   - Use Terraform 1.11+ `*_wo` + `*_wo_version` pairs for ephemeral secrets.
   - If the feature is preview, gate with `providerdata.RequirePreview` /
     `providerdata.RequirePreviewDataSource` and add a `> **Preview:**`
     callout in the schema description.
5. Register the resource and singular companion data source in
   `internal/provider/provider.go`, add `TestUnit_*` and `TestAcc_*` tests,
   and add the resource to `README.md` in alphabetical order.
6. Run `go run -C tools ./cmd/providertool check -fix -deps` and confirm zero
   errors.
