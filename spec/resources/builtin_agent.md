# Resource Contract Specification: `sreagent_builtin_agent`

`sreagent_builtin_agent` manages the writable settings of an agent that ships
with Azure SRE Agent (`BuiltInAgent`). Its companion data source is
`data.sreagent_builtin_agent` (single lookup by `name`).

Create adopts a built-in agent after checking its current settings. Destroy
restores all shipped settings. Use `sreagent_subagent` for agents you define.

Shared transport, HTML/404 guards, import validation, external-ownership
protection, and retry rules are defined in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/builtInAgents` |
| Read | `GET /api/v2/extendedAgent/builtInAgents/{name}` |
| Create / Update | `PATCH /api/v2/extendedAgent/builtInAgents/{name}` (`type: "BuiltInAgent"`) |
| Delete (reset) | `DELETE /api/v2/extendedAgent/builtInAgents/{name}` |

### JSON Payload Shape

```json
{
  "name": "azsre_incident_triage",
  "type": "BuiltInAgent",
  "properties": {
    "customInstructions": "Include the affected resource ID in every summary.",
    "allowAsTopLevelAgent": null,
    "allowAsSubagent": true
  }
}
```

Responses also return the read-only `displayName`, `description`, and
`instructions`.

## Resource Schema (`sreagent_builtin_agent`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `^azsre_[a-z0-9]+(_[a-z0-9]+)*$` | Path key. |
| `custom_instructions` | `string` | Optional | Sensitive | Non-blank, at most 16,384 bytes, no `{{`, `}}`, null bytes, or `<user-instruction>` tags | `properties.customInstructions`. Omit to clear. |
| `allow_as_top_level_agent` | `bool` | Optional | None | None | `properties.allowAsTopLevelAgent`. Omit to leave unmanaged. |
| `allow_as_subagent` | `bool` | Optional | None | None | `properties.allowAsSubagent`. Omit to leave unmanaged. |

## Data Source Schema

- **`data.sreagent_builtin_agent`:** `name` (Required), plus Computed
  `display_name`, `description`, `instructions`, `custom_instructions`,
  `allow_as_top_level_agent`, and `allow_as_subagent`. Both instruction
  attributes are sensitive.

## Provider Behavior (Unit-Tested)

- `Create` requires import if the agent has custom instructions, cannot start
  directly, or can run as a subagent. An unknown name fails validation on read.
- Before a patch or reset, the provider reads ownership and refuses to change
  externally managed agents. Diagnostics omit instruction text.
- `PATCH` sends changed settings only. Removing a tracked setting sends
  `null` to restore its shipped value. Other edits leave unmanaged flags alone.
- `Read` keeps an omitted `allow_as_*` setting null, so a change made outside
  Terraform shows no drift. Custom instructions set outside Terraform always
  show as drift. Import records the current value of every setting.
- `Delete` restores the shipped settings and leaves the agent in place.
- `Read` removes the resource from state with a warning when the agent no
  longer ships with the product.

## Observed Server Behavior (Verified 2026-12-23)

- `GET`, `PATCH`, and `DELETE` return HTTP `200` with the full object.
- `PATCH` changes only the properties in the request. An explicit `null` resets
  that property to its shipped value. `PUT` also resets every omitted property.
- Empty or whitespace-only `customInstructions` are stored as `null`.
- Forbidden text in `customInstructions` returns HTTP `400`
  (`ValidationFailure`).
- A body `name` that differs from the path returns HTTP `400`
  (`ObjectNameMismatch`). An unknown name returns HTTP `404`
  (`BuiltInAgentNotFound`).
- `azsre_incident_triage` ships with `allowAsTopLevelAgent: true` and
  `allowAsSubagent: false`.
