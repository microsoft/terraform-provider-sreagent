# Resource Contract Specification: `sreagent_mcp_server`

`sreagent_mcp_server` manages a Model Context Protocol (MCP) server connection
on an Azure SRE Agent data-plane instance. Its companion data source is
`data.sreagent_mcp_server` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| Read | `GET /api/v2/extendedAgent/connectors/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/connectors/{name}` (`type: "AgentConnector"`) |
| Delete | `DELETE /api/v2/extendedAgent/connectors/{name}` |

The route also serves connectors of other types. The provider only manages
objects with `properties.dataConnectorType` set to `Mcp`.

### JSON Payload Shape

```json
{
  "name": "contoso-inventory",
  "type": "AgentConnector",
  "properties": {
    "dataConnectorType": "Mcp",
    "identity": "system",
    "extendedProperties": {
      "type": "http",
      "endpoint": "https://inventory.contoso.com/mcp",
      "authType": "AzureARM",
      "armScope": "api://contoso-inventory/.default",
      "X-Team": "sre",
      "requireApprovalTools": ["delete_item"],
      "toolsVisibleToMetaAgent": ["*"]
    }
  }
}
```

HTTP headers are flat keys of `extendedProperties`. A header can't use the name
of a setting, and the provider rejects such names during validation.

## Resource Schema (`sreagent_mcp_server`)

Every attribute except `name` changes in place.

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | 2 to 32 letters, digits, and hyphens; starts with a letter; ends with a letter or digit; not `system-mcp*` | Path key, unique across all connectors. |
| `transport` | `string` | Optional, Computed | Default `http` | `http`, `stdio` | `extendedProperties.type`. |
| `endpoint` | `string` | Optional | None | `https`, port 443, no credentials or fragment | Required for `http`. |
| `command` | `string` | Optional | None | Not blank | Required for `stdio`. |
| `args` | `list(string)` | Optional | None | At least one value | `stdio` only. |
| `env` | `map(string)` | Optional | None | Valid variable names | `stdio` only. Sent in `envs`. |
| `env_wo` | `map(string)` | Optional, WriteOnly | None | No name shared with `env` | Merged into `envs`. |
| `auth_type` | `string` | Optional, Computed | Default `None` | `None`, `AzureARM`, `CustomHeaders`, `BearerToken`, `SpecOAuth`, `StaticOAuth` | Not sent for `stdio`. |
| `bearer_token_wo` | `string` | Optional, WriteOnly | None | Not blank | `BearerToken` only, and required there. |
| `identity` | `string` | Optional | None | `system` or a user-assigned identity resource ID | `AzureARM` only, and required there. |
| `token_scope` | `string` | Optional | None | Not blank | `armScope`. `AzureARM` only, and required there. |
| `scopes` | `set(string)` | Optional | None | No spaces in a value | `SpecOAuth` and `StaticOAuth` only. |
| `dcr_client_name` | `string` | Optional | None | Not blank | `SpecOAuth` only. |
| `oauth_client_id` | `string` | Optional | None | Not blank | `StaticOAuth` only, and required there. |
| `oauth_client_secret_wo` | `string` | Optional, WriteOnly | None | Not blank | `StaticOAuth` only. |
| `headers_wo` | `map(string)` | Optional, WriteOnly | None | Valid header names, unique ignoring case; values up to 8192 bytes without control characters | Required for `CustomHeaders`. |
| `header_names` | `set(string)` | Computed | Planned from `headers_wo` | None | Names of the stored headers. |
| `credentials_wo_version` | `int64` | Optional | None | `>= 1` | Required with any write-only attribute. |
| `require_approval_tools` | `set(string)` | Optional | None | Not blank | `requireApprovalTools`. |
| `tools_visible_to_meta_agent` | `set(string)` | Optional | None | Not blank | `toolsVisibleToMetaAgent`. Always sent. |

## Data Source Schema

- **`data.sreagent_mcp_server`:** `name` (Required), plus Computed
  `transport`, `auth_type`, `identity`, `scopes`, `header_names`,
  `require_approval_tools`, and `tools_visible_to_meta_agent`. It omits the
  settings that the server never returns.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md).
- `Create` fails with an import hint when any connector has the same name,
  whatever its type. `Read` returns an error for a connector of another type
  and keeps it in state.
- `Update` uses one `GET` to check the connector and preserve unmodeled
  properties, including masked reserved settings. It stops if the connector
  is missing. The `PUT` omits headers absent from `headers_wo`.
- `header_names` detects headers that were added or removed outside Terraform,
  although their values stay hidden.
- `endpoint`, `command`, `args`, `env`, `token_scope`, `dcr_client_name`, and
  `oauth_client_id` keep their prior state while the API masks them. After an
  import they are null, so the first apply sends the configured values.
- With `BearerToken`, a missing `bearerToken` key clears
  `credentials_wo_version` on refresh. Terraform plans an update to restore
  the token. A `null` value means the server masked the token. Terraform
  cannot detect changes to a masked value.
- Endpoint validation omits the supplied URL. MCP API errors omit response
  bodies because they can contain credentials.
- `tools_visible_to_meta_agent` is sent as `[]` when it is omitted, so a
  removed value is cleared.
- `Update` and `Delete` recheck type and ownership before writing. If the
  type changes, both operations fail. If another owner takes over, `Update`
  fails and `Delete` warns and removes only Terraform state.
- `Delete` waits until `GET` returns HTTP `404`.
- `Create` warns that `SpecOAuth` and `StaticOAuth` need an interactive
  sign-in.

## Observed Server Behavior (Verified 2026-12-23)

- `PUT` returns HTTP `200` with the stored object. `GET` returns HTTP `404`
  (`application/problem+json`) when the connector is absent. `DELETE` returns
  HTTP `204`, and the object is gone within about a second.
- `GET` returns `null` for `type`, `endpoint`, `command`, `args`, `envs`,
  `armScope`, `dcrClientName`, `oauthClientId`, every credential, and every
  header value. The keys stay visible.
- Sending `null` for a key keeps the stored value. Leaving a key out removes
  it.
- The server reconnects after a change to `endpoint`, `command`, `args`, or
  `type`, and then lists the tools of the new server.
- `toolsVisibleToMetaAgent` must be an array of tool names. A boolean is
  accepted, reads back as `null`, and has no effect.
- `AzureARM` without an identity or a scope returns HTTP `200`. The provider
  requires both.
- `StaticOAuth` without a client ID, `BearerToken` with an `Authorization`
  header, a `Host` header, and an `http` endpoint on a port other than 443
  return HTTP `400`.
- Two header names that differ only by case return HTTP `405` with an empty
  body. The provider rejects them during validation.
