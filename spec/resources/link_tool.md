# Resource Contract Specification: `sreagent_link_tool`

`sreagent_link_tool` manages a custom URL template tool (`type = "LinkTool"`) on
an Azure SRE Agent data-plane instance. Its companion data source is
`data.sreagent_link_tool` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

All custom tool types share the `/api/v2/extendedAgent/tools` name namespace on
the data plane.

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/tools` (returns all extended agent tool types) |
| Read | `GET /api/v2/extendedAgent/tools/{name}` (rejects non-`LinkTool` types) |
| Create / Update | `PUT /api/v2/extendedAgent/tools/{name}` (`type: "ExtendedAgentTool"`, `properties.type: "LinkTool"`) |
| Delete | `DELETE /api/v2/extendedAgent/tools/{name}` |

### JSON Payload Shape

```json
{
  "name": "service-runbook-link",
  "type": "ExtendedAgentTool",
  "properties": {
    "type": "LinkTool",
    "description": "Build a direct link to the service runbook.",
    "template": "https://docs.contoso.com/runbooks/{service}?region={region}",
    "parameters": [
      {
        "name": "service",
        "type": "string",
        "description": "Service name.",
        "required": true
      },
      {
        "name": "region",
        "type": "string",
        "description": "Azure region slug.",
        "required": false
      }
    ],
    "toolMode": "Auto"
  }
}
```

## Resource Schema (`sreagent_link_tool`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `^[A-Za-z0-9_-]{1,128}$` | Path key shared across all tool types. Case-preserving in state when server casing differs. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary of when the agent should use the tool. |
| `template` | `string` | Required | None | Non-blank | URL template with optional `{parameter}` placeholders. |
| `parameters` | `map(object)` | Optional | None | Non-blank map keys | Parameter definitions keyed by parameter name matching a placeholder in `template`. |
| `parameters.<name>.type` | `string` | Optional, Computed | Default `"string"` | Non-blank | Parameter type (for example `string`, `integer`, `number`, or `boolean`). |
| `parameters.<name>.description` | `string` | Optional | None | Non-blank | Optional description of the parameter. |
| `parameters.<name>.required` | `bool` | Optional, Computed | Default `false` | None | Whether the parameter is required when invoking the tool. |
| `tool_mode` | `string` | Optional, Computed | Default `"Auto"` | `Auto`, `Manual` | Invocation approval mode. |

## Data Source Schema

- **`data.sreagent_link_tool`:** `name` (Required), plus Computed attributes
  covering every resource attribute above. Returns a type-mismatch error if the
  named tool is not a `LinkTool`.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- Always writes `properties.type = "LinkTool"`. `Read` and
  `data.sreagent_link_tool` return a clear `Tool Type Mismatch` diagnostic if
  the remote tool at `{name}` has a different `properties.type`.
- Serializes `parameters` map entries into the wire `parameters` array sorted
  deterministically by parameter name, and validates that map keys are
  non-blank.
- `Update` keeps keys that the provider does not model on an existing parameter,
  such as a fixed `value`, by matching the parameter name.
- Uses static schema defaults for `tool_mode` (`"Auto"`),
  `parameters.<name>.type` (`"string"`), and `parameters.<name>.required`
  (`false`), and preserves prior `name` casing when `env.Name` matches
  case-insensitively.
- Normalizes server-defaulted empty `description` (`""`) and empty parameter
  descriptions to `null`, and preserves null-vs-empty `parameters` state.
- Leaves `connector` and `attributes` unmodeled in `ToolProperties` so
  `Update` preserves any server- or portal-managed keys on those fields.

## Observed Server Behavior (Verified 2026-12-14)

- `PUT /api/v2/extendedAgent/tools/{name}` returns HTTP `202` with the full
  canonical `ExtendedAgentTool` envelope immediately; no post-PUT refetch is
  required.
- `DELETE /api/v2/extendedAgent/tools/{name}` returns HTTP `202` when deleting
  an existing tool and HTTP `204` when the tool does not exist.
- `GET /api/v2/extendedAgent/tools` returns `{"value": [...], "nextLink": null}`
  containing all tool types (`LinkTool`, `PythonFunctionTool`, and others) in
  one collection.
- Tool names are matched case-insensitively on `GET` while preserving the
  stored casing in `name`.
- Omitted `description` defaults to `""`, omitted `parameters` defaults to
  `[]`, omitted `toolMode` defaults to `"Auto"`, and omitted parameter
  `required` defaults to `false`.
- `Agent.Framework.ToolMode` accepts only `Auto` (0) and `Manual` (1);
  lowercase input is canonicalized to PascalCase on the response.
- Omitting optional fields (`description`, `parameters`, `toolMode`) on `PUT`
  resets them to their server defaults (`""`, `[]`, `"Auto"`).
- Each returned parameter object includes a server-echoed `"value": null` field
  that is not modeled in Terraform state.
