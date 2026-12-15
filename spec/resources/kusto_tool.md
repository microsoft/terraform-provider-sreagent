# Resource Contract Specification: `sreagent_kusto_tool`

`sreagent_kusto_tool` manages a custom Azure Data Explorer (Kusto) query tool
(`type = "KustoTool"`) on an Azure SRE Agent data-plane instance. Companion
data sources are `data.sreagent_kusto_tool` (single lookup by `name`) and
`data.sreagent_kusto_tools` (sorted list of all Kusto tools).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

All custom tool types share the `/api/v2/extendedAgent/tools` name namespace on
the data plane.

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/tools` (filtered client-side to `properties.type == "KustoTool"`) |
| Read | `GET /api/v2/extendedAgent/tools/{name}` (rejects non-`KustoTool` types) |
| Create / Update | `PUT /api/v2/extendedAgent/tools/{name}` (`type: "ExtendedAgentTool"`, `properties.type: "KustoTool"`) |
| Delete | `DELETE /api/v2/extendedAgent/tools/{name}` |

### JSON Payload Shape

```json
{
  "name": "query-recent-errors",
  "type": "ExtendedAgentTool",
  "properties": {
    "type": "KustoTool",
    "description": "Query recent service errors from Azure Data Explorer.",
    "connector": "telemetry-kusto",
    "clusterUri": "https://telemetry.eastus2.kusto.windows.net",
    "database": "ServiceTelemetry",
    "query": "ServiceLogs | where Service == '{service}' and Level == 'Error' | take {limit}",
    "parameters": [
      {
        "name": "service",
        "type": "string",
        "description": "Target service name.",
        "required": true
      },
      {
        "name": "limit",
        "type": "integer",
        "description": "Maximum number of rows to return.",
        "required": false
      }
    ],
    "toolMode": "Auto"
  }
}
```

## Resource Schema (`sreagent_kusto_tool`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key shared across all tool types. Case-preserving in state when server casing differs. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary of when the agent should use the tool. |
| `connector` | `string` | Optional | None | Non-blank | Name of a Kusto data connector configured on the SRE Agent instance. |
| `cluster_uri` | `string` | Optional | None | Non-blank | Optional direct Azure Data Explorer cluster URI (for example `https://help.kusto.windows.net`). |
| `database` | `string` | Required | None | Non-blank | Target Kusto database name executed against the cluster or connector. |
| `query` | `string` | Required | None | Non-blank | KQL query string with optional `{parameter}` placeholders. Load from disk with `file("${path.module}/...")`. |
| `parameters` | `list(object)` | Optional | None | Unique non-blank `name` values | Ordered parameter definitions (`name`, `type`, `description`, `required`). |
| `parameters[].name` | `string` | Required | None | Non-blank | Parameter name matching a placeholder in `query`. |
| `parameters[].type` | `string` | Optional, Computed | Default `"string"` | Non-blank | Parameter type (for example `string`, `integer`, `number`, or `boolean`). |
| `parameters[].description` | `string` | Optional | None | Non-blank | Optional description of the parameter. |
| `parameters[].required` | `bool` | Optional, Computed | Default `false` | None | Whether the parameter is required when invoking the tool. |
| `tool_mode` | `string` | Optional, Computed | Default `"Auto"` | `Auto`, `Manual` | Invocation approval mode. |

## Data Source Schemas

- **`data.sreagent_kusto_tool`:** `name` (Required), plus Computed attributes
  covering every resource attribute above. Returns a type-mismatch error if the
  named tool is not a `KustoTool`.
- **`data.sreagent_kusto_tools`:** Computed `kusto_tools` list filtered to
  `properties.type == "KustoTool"` and sorted by `name`, using the same item
  attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- Always writes `properties.type = "KustoTool"`. `Read` and
  `data.sreagent_kusto_tool` return a clear `Tool Type Mismatch` diagnostic if
  the remote tool at `{name}` has a different `properties.type`.
- `UpdateTool` verifies the existing remote `properties.type` during its
  pre-PUT read and refuses to overwrite a tool belonging to another tool type
  with `ErrToolTypeMismatch` (`Tool Type Mismatch`), even when Terraform runs
  with `-refresh=false`.
- `ValidateConfig` rejects duplicate parameter names within `parameters`.
- Uses static schema defaults for `tool_mode` (`"Auto"`), `parameters[].type`
  (`"string"`), and `parameters[].required` (`false`), and preserves prior
  `name` casing when `env.Name` matches case-insensitively.
- Normalizes server-defaulted empty `description` (`""`) and empty parameter
  descriptions to `null`, and preserves null-vs-empty `parameters` state.
- Modeled key sets in `UpdateTool` are scoped per tool type: `KustoTool`
  updates treat `connector`, `clusterUri`, `database`, `query`, `description`,
  `parameters`, and `toolMode` as modeled (so omitting optional fields clears
  them) while preserving unmodeled Kusto keys (`mode`, `function`, `file`,
  `clusterHint`, `regionalClusterGroups`, `displayOptions`, and `attributes`).
  `LinkTool` and `PythonFunctionTool` updates continue to preserve `connector`
  as an unmodeled key.

## Observed Server Behavior (Verified 2026-12-14)

- `PUT /api/v2/extendedAgent/tools/{name}` returns HTTP `202` with the full
  canonical `ExtendedAgentTool` envelope immediately; no post-PUT refetch is
  required.
- `DELETE /api/v2/extendedAgent/tools/{name}` returns HTTP `202` when deleting
  an existing tool and HTTP `204` when the tool does not exist.
- `GET /api/v2/extendedAgent/tools` returns `{"value": [...], "nextLink": null}`
  containing all tool types in one collection.
- Tool names are matched case-insensitively on `GET` while preserving the
  stored casing in `name`.
- The server does not synchronously validate that `connector` references an
  existing ARM connector on the agent; it accepts any string or `null` and
  echoes it back verbatim.
- `PUT` echoes additional Kusto-specific server fields alongside the core
  fields: `mode` (defaults to `"Function"`), `function` (`null`), `file`
  (`null`), `clusterHint` (`null`), `regionalClusterGroups` (`null`),
  `clusterUri` (`null` or echoed string), `displayOptions` (`null`), and
  `attributes` (`null`).
- Omitted `connector` and `clusterUri` default to `null`, omitted `description`
  defaults to `""`, omitted `database` defaults to `""`, omitted `query`
  defaults to `null`, omitted `parameters` defaults to `[]`, omitted `toolMode`
  defaults to `"Auto"`, omitted parameter `type` defaults to `null`, and
  omitted parameter `required` defaults to `false`.
- `Agent.Framework.ToolMode` accepts `Auto` and `Manual`; lowercase input (such
  as `"manual"`) is canonicalized to PascalCase on the response.
- Omitting optional fields (`connector`, `clusterUri`, `description`,
  `parameters`, `toolMode`) on `PUT` resets them to their server defaults
  (`null`, `null`, `""`, `[]`, `"Auto"`).
- Each returned parameter object includes a server-echoed `"value": null` field
  that is not modeled in Terraform state.
