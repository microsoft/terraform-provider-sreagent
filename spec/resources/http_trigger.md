# Resource Contract Specification: `sreagent_http_trigger`

`sreagent_http_trigger` manages an inbound webhook HTTP trigger on an Azure SRE
Agent data-plane instance. Its companion data source is
`data.sreagent_http_trigger` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/httpTriggers` |
| Read | `GET /api/v2/extendedAgent/httpTriggers/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/httpTriggers/{name}` (`type: "HttpTrigger"`, always re-fetches via `GET` because `PUT` returns an acknowledgement) |
| Delete | `DELETE /api/v2/extendedAgent/httpTriggers/{name}` |

### JSON Payload Shape

Request body sent on `PUT`:

```json
{
  "name": "alert-webhook",
  "type": "HttpTrigger",
  "properties": {
    "description": "Investigate inbound alert payloads from monitoring webhooks.",
    "agentPrompt": "Investigate the attached alert payload and summarize probable root cause.",
    "agent": "incident-investigator",
    "agentMode": "review",
    "modelTier": "GeneralPurpose",
    "threadId": "11111111-2222-3333-4444-555555555555"
  }
}
```

Inbound calls to `triggerUrl` authenticate with a Microsoft Entra ID bearer
token scoped to `https://azuresre.dev`; the API neither accepts nor returns
webhook secrets or signing keys.

## Resource Schema (`sreagent_http_trigger`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Matched case-sensitively on the HTTP trigger route. |
| `agent_prompt` | `string` | Optional | None | Non-blank | Prompt sent on inbound webhook invocation. |
| `description` | `string` | Optional | None | Non-blank | Human-readable description. |
| `agent` | `string` | Optional | None | Non-blank | Optional target subagent name (`sreagent_subagent.name`). |
| `agent_mode` | `string` | Optional, Computed | Default `"review"` | `review`, `autonomous`; `readonly` warns | Static constant default. |
| `model_tier` | `string` | Optional | None | Case-insensitive `ReasoningHeavy`, `ReasoningFast`, `GeneralPurpose`, `SmallFast` | Optional model tier override. |
| `thread_id` | `string` | Optional | None | GUID (`8-4-4-4-12` hex) | Optional conversation thread GUID. |
| `trigger_url` | `string` | Computed | `UseStateForUnknown()` | None | Server-generated HTTPS webhook URL. |
| `trigger_enabled` | `bool` | Computed | `UseStateForUnknown()` | None | Read-only enabled flag returned by the server. |
| `created_by` | `string` | Computed | `UseStateForUnknown()` | None | Server-recorded creator identity. |
| `created_at` | `string` | Computed | `UseStateForUnknown()` | None | Server-recorded UTC creation timestamp. |

## Data Source Schema

- **`data.sreagent_http_trigger`:** `name` (Required), plus Computed attributes
  covering every resource attribute above.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors in [README.md](README.md).
- Sets `refetchAfterPut = true` on `extensionClient` so every `PUT` performs an
  unconditional follow-up `GET`.
- Uses static default `"review"` for `agent_mode` and `UseStateForUnknown()`
  for server-computed `trigger_url`, `trigger_enabled`, `created_by`, and
  `created_at`.
- Sends `""` for unset `agent_prompt`, `description`, `agent`, and `model_tier`
  so `PUT` clears them in-place, while omitting unset `thread_id` (`null`).

## Observed Server Behavior (Verified 2026-12-14)

- `PUT` with `agentMode: "autonomous"` requires
  `Microsoft.App/agents/threads/approve/action`, whatever mode the agent runs
  in, and returns HTTP `403` without it. `SRE Agent Administrator` grants it.
- The server accepts and stores the retired `readonly` mode and runs it as
  `review`. The provider accepts it with a deprecation warning.
- `PUT /api/v2/extendedAgent/httpTriggers/{name}` returns an acknowledgement
  (`{"triggerId": "...", "message": "..."}`) rather than the stored envelope.
- `triggerEnabled` is read-only on `PUT`; toggling enabled state is unsupported
  on this route.
- `threadId` rejects `""` as an invalid GUID and clears to `null` when omitted,
  while `agentPrompt`, `description`, `agent`, and `modelTier` preserve prior
  values on `null`/omission and clear on `""`.
- HTTP trigger names are matched case-sensitively.
- Runtime telemetry (`lastExecutionTime`, `executionCount`,
  `triggerLastCalledAt`) is excluded from managed state to avoid drift.
