# Resource Contract Specification: `sreagent_link_tool`

`sreagent_link_tool` manages a custom URL template tool (`type = "LinkTool"`) on
an Azure SRE Agent data-plane instance. Companion data sources are
`data.sreagent_link_tool` (single lookup by `name`) and
`data.sreagent_link_tools` (sorted list of all link tools).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

All custom tool types share the `/api/v2/extendedAgent/tools` name namespace on
the data plane.

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/tools` (filtered client-side to `properties.type == "LinkTool"`) |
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
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key shared across all tool types. Case-preserving in state when server casing differs. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary of when the agent should use the tool. |
| `template` | `string` | Required | None | Non-blank | URL template with optional `{parameter}` placeholders. |
| `parameters` | `list(object)` | Optional | None | Unique non-blank `name` values | Ordered parameter definitions (`name`, `type`, `description`, `required`). |
| `parameters[].name` | `string` | Required | None | Non-blank | Parameter name matching a placeholder in `template`. |
| `parameters[].type` | `string` | Optional, Computed | Default `"string"` | Non-blank | Parameter type (for example `string`, `integer`, `number`, or `boolean`). |
| `parameters[].description` | `string` | Optional | None | Non-blank | Optional description of the parameter. |
| `parameters[].required` | `bool` | Optional, Computed | Default `false` | None | Whether the parameter is required when invoking the tool. |
| `tool_mode` | `string` | Optional, Computed | Default `"Auto"` | `Auto`, `Manual` | Invocation approval mode. |

## Data Source Schemas

- **`data.sreagent_link_tool`:** `name` (Required), plus Computed attributes
  covering every resource attribute above. Returns a type-mismatch error if the
  named tool is not a `LinkTool`.
- **`data.sreagent_link_tools`:** Computed `link_tools` list filtered to
  `properties.type == "LinkTool"` and sorted by `name`, using the same item
  attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- Always writes `properties.type = "LinkTool"`. `Read` and
  `data.sreagent_link_tool` return a clear `Tool Type Mismatch` diagnostic if
  the remote tool at `{name}` has a different `properties.type`.
- `ValidateConfig` rejects duplicate parameter names within `parameters`.
- Uses static schema defaults for `tool_mode` (`"Auto"`), `parameters[].type`
  (`"string"`), and `parameters[].required` (`false`), and preserves prior
  `name` casing when `env.Name` matches case-insensitively.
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
