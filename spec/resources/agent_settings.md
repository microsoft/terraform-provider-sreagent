# Resource Contract Specification: `sreagent_agent_settings`

`sreagent_agent_settings` manages the singleton `default` global settings
object on an Azure SRE Agent data-plane instance. Its companion data source
is `data.sreagent_agent_settings`.

Shared transport, unmodeled-key preservation, HTML/404 guards,
external-ownership protection, and retry rules are defined in
[README.md](README.md). Singleton exceptions to those shared rules are
documented below.

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| Read | `GET /api/v2/extendedAgent/globalSettings/default` |
| Create / Update | `PUT /api/v2/extendedAgent/globalSettings/default` (`type: "GlobalSettings"`) |

The data plane does not expose a list route or a `DELETE` route for global
settings.

### JSON Payload Shape

```json
{
  "name": "default",
  "type": "GlobalSettings",
  "properties": {
    "customInstructions": "Always cite the runbook section used during triage.",
    "toolPermissions": {
      "allow": ["RunAzCliReadCommands"],
      "ask": ["RunAzCliWriteCommands"],
      "deny": ["UploadKnowledgeDocument"]
    },
    "toolStatuses": [
      {"name": "MitigateIncident", "enabled": true},
      {"name": "ResolveIncident", "enabled": true}
    ],
    "skillStatuses": [
      {"name": "servicenow_incident_management", "enabled": true}
    ],
    "approvalExpirationSetting": {
      "enabled": true,
      "approvalExpirationInMinutes": 30
    }
  }
}
```

## Resource Schema (`sreagent_agent_settings`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `id` | `string` | Computed | `UseStateForUnknown()` | None | Fixed singleton identifier (`"default"`). |
| `custom_instructions` | `string` | Optional | None | Non-blank, at most 16,384 bytes, no `{{`, `}}`, null bytes, or `<user-instruction>` tags | Agent-wide custom instructions (`properties.customInstructions`). Omit to clear to `""`. |
| `tool_permissions` | `object` | Optional | None | Non-blank entries, no entries that differ only by case, at most 1,000 in total | Nested `allow`, `ask`, and `deny` `set(string)` attributes. |
| `approval_expiration` | `object` | Optional | None | `expiration_in_minutes` from 1 to 1440 | Nested `enabled` (`bool`, Required) and `expiration_in_minutes` (`int64`, Optional). |
| `tool_statuses` | `map(bool)` | Optional | None | Non-blank keys, unique ignoring case | Built-in tool overrides merged into `toolStatuses`. |
| `mcp_tool_statuses` | `map(bool)` | Optional | None | Non-blank keys, unique ignoring case | MCP tool enablement overrides merged via `PATCH /api/v2/extendedAgent/toolSettings/mcp`. |
| `custom_tool_statuses` | `map(bool)` | Optional | None | Non-blank keys, unique ignoring case | Custom tool enablement overrides merged via `PATCH /api/v2/extendedAgent/toolSettings/custom`. |
| `skill_statuses` | `map(bool)` | Optional | None | Non-blank keys, unique ignoring case | Skill overrides merged into `skillStatuses`. |

## Data Source Schema (`data.sreagent_agent_settings`)

`data.sreagent_agent_settings` takes no input arguments. It exposes Computed
attributes matching every resource attribute above. `tool_statuses` and
`skill_statuses` return only the overrides reported by the agent.
When `GET` returns a confirmed JSON `404`, the
data source returns clean empty defaults (`custom_instructions = null`, empty
permission sets and status maps, and `approval_expiration.enabled = false`) to
match `az sre agent settings show`.

## Provider Behavior (Unit-Tested)

- **Singleton Create adopts via read-modify-write with reset warning:** Unlike
  named resources, `Create` does not fail when
  `GET /api/v2/extendedAgent/globalSettings/default` returns HTTP `200`,
  because live agents pre-seed `default`. `Create` reads the current singleton
  first and emits a warning listing any omitted attributes
  (`custom_instructions`, `tool_permissions`, `approval_expiration`) that have
  non-default values on the server, advising `terraform import` first. Both
  `Create` and `Update` execute a read-modify-write `GET` followed by `PUT`,
  aborting without `PUT` on HTTP `404`, HTML (`ErrRouteUnavailable`), or
  transport errors so a transient `404` never wipes server-seeded statuses.
- **All-or-nothing `toolPermissions` normalization:** Every outgoing `PUT`
  includes all three `allow`, `ask`, and `deny` arrays inside `toolPermissions`,
  serializing omitted or empty lists as `[]` rather than `null`.
- **Status overrides:** `PUT` preserves unmanaged entries. Names match ignoring
  case. Terraform keeps the configured key spelling and tracks only managed entries.
  After a write, a missing override retains the planned value.
- **Refresh:** For missing tool overrides, the provider reads `defaultMode` from
  `GET /api/v2/extendedAgent/toolInventories/builtin`. If the route is unavailable,
  Terraform warns and retains the previous value. Other request failures stop refresh.
  Terraform keeps the prior value for missing skills and tools with no inventory entry.
  It cannot detect an external reset to a default it cannot read.
- **Unmodeled property preservation:** Read-modify-write copies forward any
  unmodeled top-level `properties.*` keys while excluding ownership markers and
  read-only server metadata. Outgoing `PUT` envelopes omit top-level `tags`.
- **Import semantics:** `ImportState` accepts only the exact ID `"default"` and
  rejects empty strings, traversal segments, and other names. The immediate
  post-import `Read` populates the full `tool_statuses` and `skill_statuses`
  maps returned by the server.
- **State-only Delete:** Because the API has no `DELETE` route, `Delete` does
  not send a remote HTTP request. It emits a warning explaining that the
  singleton `default` settings remain on the agent and removes only the
  Terraform state entry.
- **HTML, 404, and external-ownership guards:** Inherits the shared HTML-before-404
  classification, empty HTTP `200` rejection, gateway retries, and
  external-ownership protection from [README.md](README.md). In `Read`, a JSON
  `404` returns an error rather than removing the singleton from state so a
  transient `404` cannot trigger a destructive recreate.

## Observed Server Behavior (Verified 2026-12-14)

- `GET /api/v2/extendedAgent/globalSettings/default` on an existing agent
  returns HTTP `200` `application/json` with `type: "GlobalSettings"`,
  `tags: null`, empty `customInstructions`, empty `toolPermissions` (`allow`,
  `ask`, `deny` as `[]`), `approvalExpirationSetting` (`enabled: false`,
  `approvalExpirationInMinutes: null`), and `toolStatuses` and `skillStatuses` arrays.
- `PUT /api/v2/extendedAgent/globalSettings/default` rejects any envelope
  containing a top-level `tags` key (even `tags: null`) with HTTP `400`
  (`ExtensionConfigurationValidationFailure`).
- The agent stores overrides that differ from the built-in defaults. On 2026-12-29,
  the inventory returned `enabled`, `always`, and `disabled` modes even when both
  status arrays were empty. Unknown built-in tool names return HTTP `400`.
- Disabling a tool whose `defaultMode` is `always` (for example `ReadFile`) is
  rejected with HTTP `400`.
- `PUT` requires `Microsoft.App/agents/extendedagents/write` and
  `Microsoft.App/agents/threads/approve/action`. `SRE Agent Administrator`
  grants both.
- `GET /api/v2/extendedAgent/globalSettings` (collection path) and
  `GET /api/v2/extendedAgent/globalSettings/<other>` return HTTP `200`
  `text/html` (SPA fallback).
- When `toolPermissions` is sent in a `PUT` payload, the server requires all
  three arrays (`allow`, `ask`, `deny`) to be present and rejects partial
  objects with HTTP `400`.
- `PUT /api/v2/extendedAgent/globalSettings/default` with
  `approvalExpirationSetting: {"enabled": true, "approvalExpirationInMinutes": null}`
  succeeds with HTTP `200`, does not inject a default integer, and echoes
  `{"enabled": true, "approvalExpirationInMinutes": null}` cleanly on both the
  `PUT` response and subsequent `GET` readback (verified 2026-12-14).
