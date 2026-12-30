# Resource Contract Specification: `sreagent_scheduled_task`

`sreagent_scheduled_task` manages a cron-triggered scheduled task on an Azure
SRE Agent data-plane instance. Its companion data source is
`data.sreagent_scheduled_task` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/scheduledtasks` |
| Read | `GET /api/v2/extendedAgent/scheduledtasks/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/scheduledtasks/{name}` (`type: "ScheduledTask"`) |
| Delete | `DELETE /api/v2/extendedAgent/scheduledtasks/{name}` |

### JSON Payload Shape

```json
{
  "name": "daily-health-digest",
  "type": "ScheduledTask",
  "properties": {
    "description": "Summarize overnight Azure resource health alerts.",
    "cronExpression": "0 9 * * 1-5",
    "agentPrompt": "Review resource health events from the last 24 hours and summarize open issues.",
    "agent": "incident-investigator",
    "agentMode": "review",
    "status": "Active",
    "startTime": "2026-07-01T00:00:00Z",
    "endTime": "2026-12-31T23:59:59Z",
    "maxExecutions": 100,
    "threadId": null,
    "notificationChannel": "ops-digest",
    "modelTier": "GeneralPurpose"
  }
}
```

## `enabled` and `status` Mapping

The server controls pause state through `properties.status` (`Active` vs
`Paused`) and may also transition tasks to terminal statuses (`Completed`,
`Failed`, `Expired`).

| `GET` wire `status` | Refreshed `enabled` | Refreshed `status` |
|---|---|---|
| `"Active"` | `true` | `"Active"` |
| `"Paused"` | `false` | `"Paused"` |
| `"Completed"`, `"Failed"`, `"Expired"` | `true` (`status != "Paused"`) | Server value verbatim |

On `Create`, `enabled = true` sends `"Active"` and `enabled = false` sends
`"Paused"`. On `Update`, `properties.status` is sent only when `enabled`
changes (`!plan.Enabled.Equal(state.Enabled)`), so terminal tasks produce an
empty plan with `enabled = true` and are never silently reactivated when other
attributes are updated.

## Resource Schema (`sreagent_scheduled_task`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `cron_expression` | `string` | Required | None | 5-field UTC cron | Six-field expressions with seconds are rejected. |
| `agent_prompt` | `string` | Required | None | Non-blank | Prompt sent when the schedule fires. |
| `description` | `string` | Optional | None | Non-blank | Human-readable summary. |
| `enabled` | `bool` | Optional, Computed | Default `true` | None | `true` = not paused; `false` = `Paused`. |
| `status` | `string` | Computed | None | None | Live server status (`Active`, `Paused`, `Completed`, `Failed`, `Expired`). |
| `agent_mode` | `string` | Optional, Computed | Default `"autonomous"` | `review`, `autonomous`; `readonly` warns | Static constant default. |
| `agent` | `string` | Optional | `RequiresReplace()` | Non-blank | Target subagent name. |
| `start_time` | `string` | Optional, Computed | `UseStateForUnknown()` unless cron changes and the value is omitted | RFC 3339 UTC (`Z`) | Uses the server timestamp when omitted. |
| `end_time` | `string` | Optional | `RequiresReplaceIf` (non-null to null) | RFC 3339 UTC (`Z`); `> start_time` | Updates in-place between timestamps; removing forces replacement. |
| `max_executions` | `int64` | Optional | `RequiresReplaceIf` (non-null to null) | `>= 1` | Updates in-place between positive integers; removing forces replacement. |
| `thread_id` | `string` | Optional | None | GUID | Optional conversation thread ID. |
| `notification_channel` | `string` | Optional | None | Non-blank | Optional notification channel name. |
| `model_tier` | `string` | Optional | None | Case-insensitive `ReasoningHeavy`, `ReasoningFast`, `GeneralPurpose`, `SmallFast` | Optional model tier override. |
| `created_by` | `string` | Computed | `UseStateForUnknown()` | None | Server-recorded creator identity. |

## Data Source Schema

- **`data.sreagent_scheduled_task`:** `name` (Required), plus Computed
  attributes covering every resource attribute above.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors in [README.md](README.md).
- Uses static defaults for `enabled` (`true`) and `agent_mode`
  (`"autonomous"`), and `UseStateForUnknown()` for server-computed `start_time`
  and `created_by`. When cron changes, `ModifyPlan` marks an omitted `start_time` unknown.
- For a configured past `start_time`, Terraform records the server's adjusted timestamp in private state after a cron change.
  Refresh keeps the configured value only while the server still returns that timestamp.
- Maps `enabled = (status != "Paused")` and sends `status` on `Update` only
  when `enabled` changed.
- Sends `""` for unset `description`, `model_tier`, and `notification_channel`
  so `PUT` clears them in place. Sends JSON `null` for an unset `thread_id`.
- `ValidateConfig` requires `end_time` strictly after `start_time` when both
  are set.

## Observed Server Behavior (Verified 2026-12-14)

- Cron schedules and timestamps run in UTC with no separate timezone field.
- On 2026-12-29, a `PUT` without `threadId` kept the previous thread ID.
  Sending `"threadId": null` cleared it.
- On 2026-12-29, changing `cronExpression` on a paused task moved a past
  `startTime` to the current time. This happened with and without `startTime` in the request.
- Without `agentMode`, the server defaults scheduled tasks to `"autonomous"`
  even if the parent agent runs in review mode.
- On `PUT`, the server ignores changes to `agent`, preserves `endTime`,
  `maxExecutions`, `modelTier`, and `notificationChannel` when sent as `null`,
  and clears `modelTier` and `notificationChannel` when sent as `""`.
- `PUT` with `agentMode: "autonomous"` requires
  `Microsoft.App/agents/threads/approve/action`, whatever mode the agent runs
  in, and returns HTTP `403` without it. `SRE Agent Administrator` grants it.
- The server accepts and stores the retired `readonly` mode and runs it as
  `review`. The provider accepts it with a deprecation warning.
- Runtime execution context (`executionContext`) and run history are excluded
  from managed state so background runs do not cause plan drift.
