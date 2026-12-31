# Resource Contract Specification: `sreagent_python_tool`

`sreagent_python_tool` manages a custom Python function tool
(`type = "PythonFunctionTool"`) on an Azure SRE Agent data-plane instance.
Its companion data source is `data.sreagent_python_tool` (single lookup by
`name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

All custom tool types share the `/api/v2/extendedAgent/tools` name namespace on
the data plane.

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/tools` (returns all extended agent tool types) |
| Read | `GET /api/v2/extendedAgent/tools/{name}` (accepts `PythonFunctionTool` and legacy `PythonTool`; rejects other types) |
| Create / Update | `PUT /api/v2/extendedAgent/tools/{name}` (`type: "ExtendedAgentTool"`, `properties.type: "PythonFunctionTool"`) |
| Delete | `DELETE /api/v2/extendedAgent/tools/{name}` |

### JSON Payload Shape

```json
{
  "name": "parse-error-rate",
  "type": "ExtendedAgentTool",
  "properties": {
    "type": "PythonFunctionTool",
    "description": "Calculate error percentage from request and failure counts.",
    "functionCode": "def main(total: int, errors: int):\n    return {'error_rate': (errors / total) if total else 0.0}",
    "parameters": [
      {
        "name": "total",
        "type": "integer",
        "description": "Total request count.",
        "required": true
      },
      {
        "name": "errors",
        "type": "integer",
        "description": "Failed request count.",
        "required": true
      }
    ],
    "timeoutSeconds": 60,
    "dependencies": ["requests>=2.31.0"],
    "authEnabled": true,
    "authScopes": ["https://management.azure.com/.default"],
    "toolMode": "Auto"
  }
}
```

## Resource Schema (`sreagent_python_tool`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `^[A-Za-z0-9_-]{1,128}$` | Path key shared across all tool types. Case-preserving in state when server casing differs. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary of when the agent should use the tool. |
| `function_code` | `string` | Required | None | Non-blank | Python source code. Load from disk with `file("${path.module}/...")`. Do not hardcode secrets because Terraform state stores this value in plaintext. |
| `parameters` | `map(object)` | Optional | None | Non-blank map keys | Parameter definitions keyed by parameter name passed to the Python function. |
| `parameters.<name>.type` | `string` | Optional, Computed | Default `"string"` | Non-blank | JSON Schema parameter type (`string`, `integer`, `number`, `boolean`, `array`, `object`). |
| `parameters.<name>.description` | `string` | Optional | None | Non-blank | Optional description of the parameter. |
| `parameters.<name>.required` | `bool` | Optional, Computed | Default `false` | None | Whether the parameter is required when invoking the tool. |
| `timeout_seconds` | `int64` | Optional, Computed | Default `120` | `>= 1` | Execution timeout in seconds (static constant default). |
| `dependencies` | `set(string)` | Optional | None | Non-blank elements | Unordered set of pip package requirements (for example `requests>=2.31.0`). |
| `auth_enabled` | `bool` | Optional, Computed | Default `false` | None | Whether Microsoft Entra managed identity authentication is enabled. |
| `auth_scopes` | `set(string)` | Optional | None | Non-blank elements | Unordered set of OAuth2 scopes requested when `auth_enabled` is `true`. |
| `tool_mode` | `string` | Optional, Computed | Default `"Auto"` | `Auto`, `Manual` | Invocation approval mode. |

## Data Source Schema

- **`data.sreagent_python_tool`:** `name` (Required), plus Computed attributes
  covering every resource attribute above. Accepts `PythonFunctionTool` and
  legacy `PythonTool`; returns a type-mismatch error for other tool types.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- Always writes `properties.type = "PythonFunctionTool"`. `Read` and
  `data.sreagent_python_tool` accept both `"PythonFunctionTool"` and legacy
  `"PythonTool"`, while rejecting other tool types with a clear
  `Tool Type Mismatch` diagnostic.
- Serializes `parameters` map entries into the wire `parameters` array sorted
  deterministically by parameter name, and validates that map keys are
  non-blank.
- `ValidateConfig` rejects non-empty `auth_scopes` when `auth_enabled` is
  `false` or omitted.
- `Update` keeps keys that the provider does not model on an existing parameter,
  such as a fixed `value`, by matching the parameter name.
- `ValidateConfig` warns when `timeout_seconds` is below 5 or above 900, because
  the agent stores the value but runs the tool within that range. It also warns
  when `function_code` defines no `main` function, which the agent calls.
- Uses static schema defaults for `timeout_seconds` (`120`), `auth_enabled`
  (`false`), `tool_mode` (`"Auto"`), `parameters.<name>.type` (`"string"`), and
  `parameters.<name>.required` (`false`), and preserves prior `name` casing
  when `env.Name` matches case-insensitively.
- Normalizes server-defaulted empty `description` (`""`) and empty parameter
  descriptions to `null`, and preserves null-vs-empty state on `parameters`,
  `dependencies`, and `auth_scopes`.
- Leaves `connector` and `attributes` unmodeled in `ToolProperties` so
  `Update` preserves any server- or portal-managed keys on those fields.

## Observed Server Behavior (Verified 2026-12-14)

- `PUT /api/v2/extendedAgent/tools/{name}` returns HTTP `202` with the full
  canonical `ExtendedAgentTool` envelope immediately; no post-PUT refetch is
  required.
- Sending legacy `properties.type = "PythonTool"` on `PUT` is rejected with
  HTTP `400` (`Read unrecognized type discriminator id 'PythonTool'`); writes
  must use `"PythonFunctionTool"`.
- `DELETE /api/v2/extendedAgent/tools/{name}` returns HTTP `202` when deleting
  an existing tool and HTTP `204` when the tool does not exist.
- `GET /api/v2/extendedAgent/tools` returns `{"value": [...], "nextLink": null}`
  containing all tool types together.
- Tool names are matched case-insensitively on `GET` while preserving stored
  casing in `name`.
- Omitted `timeoutSeconds` defaults to `120`, omitted `authEnabled` defaults to
  `false`, omitted `dependencies` and `authScopes` default to `null`, omitted
  `description` defaults to `""`, omitted `parameters` defaults to `[]`, and
  omitted `toolMode` defaults to `"Auto"`.
- `Agent.Framework.ToolMode` accepts only `Auto` (0) and `Manual` (1);
  lowercase input is canonicalized to PascalCase on the response.
- Omitting optional fields on `PUT` resets them to their server defaults
  (`timeoutSeconds: 120`, `authEnabled: false`, `dependencies: null`,
  `authScopes: null`, `description: ""`, `parameters: []`, `toolMode: "Auto"`).
- The server accepts `0` and negative integers for `timeoutSeconds` without
  error; the provider validates `timeout_seconds >= 1` at plan time.
- Each returned parameter object includes a server-echoed `"value": null` field
  that is not modeled in Terraform state.
