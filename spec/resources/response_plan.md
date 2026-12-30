# Resource Contract Specification: `sreagent_response_plan`

`sreagent_response_plan` manages an incident response plan (incident filter) on
an Azure SRE Agent data-plane instance. Its companion data source is
`data.sreagent_response_plan` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/incidentManagement/incidentFilters` |
| Read | `GET /api/v2/incidentManagement/incidentFilters/{name}` |
| Create / Update | `PUT /api/v2/incidentManagement/incidentFilters/{name}` (`type: "IncidentFilter"`) |
| Delete | `DELETE /api/v2/incidentManagement/incidentFilters/{name}` |

### JSON Payload Shape

Unlike extension routes under `/api/v2/extendedAgent/`, `incidentFilters` uses
`properties.name` as the portal display name while the top-level envelope
`name` matches the URL path segment.

```json
{
  "name": "sev1-api-alerts",
  "type": "IncidentFilter",
  "properties": {
    "name": "Sev1 API Alerts",
    "incidentPlatform": "AzMonitor",
    "handlingAgent": "incident-investigator",
    "agentMode": "review",
    "isEnabled": true,
    "priorities": ["Sev0", "Sev1"],
    "titleContains": "api-gateway",
    "titleNotContains": ["synthetic", "canary"],
    "impactedService": "checkout-api",
    "alertId": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.Insights/metricAlerts/api-5xx",
    "azMonitorFilterSettings": {
      "targetResourceType": "Microsoft.App/containerApps",
      "targetResource": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.App/containerApps/checkout-api"
    },
    "mergeEnabled": true,
    "mergeWindowHours": 3,
    "maxAutomatedInvestigationAttempts": 3
  }
}
```

ServiceNow filters are flat keys in the same `properties` object:

```json
{
  "incidentPlatform": "ServiceNow",
  "assignmentGroups": ["Database", "Network Operations"],
  "state": "1",
  "category": "network",
  "subcategory": "dns",
  "configurationItem": "checkout-lb",
  "callerId": "Monitoring",
  "location": "West",
  "impact": "1",
  "urgency": "1",
  "severity": "1",
  "customFields": [{ "field": "u_region", "value": "west" }]
}
```

## Resource Schema (`sreagent_response_plan`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Matched case-sensitively. |
| `display_name` | `string` | Optional, Computed | Defaults to `name` when omitted | Non-blank | Portal display name (`properties.name`). |
| `incident_platform` | `string` | Required | None | `OneOf(AzMonitor, PagerDuty, ServiceNow)` | Must match the incident management platform configured on the agent. A mismatch returns HTTP `400`. |
| `handling_agent` | `string` | Required | None | Non-blank | Existing subagent name (`sreagent_subagent.name`) or `meta_agent`. |
| `agent_mode` | `string` | Optional, Computed | Default `"autonomous"` | `review`, `autonomous`; `readonly` warns | Static constant default. |
| `enabled` | `bool` | Optional, Computed | Default `true` | None | Maps to `properties.isEnabled`. |
| `priorities` | `set(string)` | Optional | None | Non-blank elements | Severity/priority values (`Sev0` to `Sev4` for `AzMonitor`, `1` to `5` for `ServiceNow`, usually `P1` to `P5` for `PagerDuty`). |
| `title_contains` | `string` | Optional | None | Non-blank | Mutually exclusive with `title_contains_all` and `title_contains_any`. |
| `title_contains_all` | `set(string)` | Optional | None | Non-blank elements | AND keywords; mutually exclusive with `title_contains`. |
| `title_contains_any` | `set(string)` | Optional | None | Non-blank elements | OR keywords; mutually exclusive with `title_contains`. |
| `title_not_contains` | `set(string)` | Optional | None | Non-blank elements | Exclusion keywords. |
| `incident_types` | `set(string)` | Optional | None | Non-blank elements | Sent as `incidentTypes`. |
| `impacted_service` | `string` | Optional | None | Non-blank | Owning/impacted service filter. Conflicts with `service_now.assignment_groups`. |
| `owning_team_ids` | `set(string)` | Optional | None | Non-blank elements | Decodes JSON strings or integers; falls back to `owningTeamId`. |
| `alert_id` | `string` | Optional | None | Non-blank | Alert rule identifier filter. |
| `target_resource_type` | `string` | Optional | None | Non-blank | Valid only when `incident_platform = "AzMonitor"`. |
| `target_resource` | `string` | Optional | None | Non-blank | Valid only when `incident_platform = "AzMonitor"`. |
| `service_now` | `object` | Optional | None | At least one filter set | Valid only when `incident_platform = "ServiceNow"`. |
| `service_now.assignment_groups` | `set(string)` | Optional | None | 1 to 20 values, 256 characters each, no surrounding whitespace | All `sys_id` values or all display names. |
| `service_now.state`, `category`, `subcategory`, `configuration_item`, `caller_id`, `location`, `impact`, `urgency`, `severity` | `string` | Optional | None | Non-blank | Map to the camel-case key of the same name. |
| `service_now.custom_fields` | `map(string)` | Optional | None | 1 to 20 entries; keys match `u_*` and are at most 80 characters; values are 1 to 512 characters without surrounding whitespace | Sent as a list of `{field, value}` sorted by field. |
| `merge_enabled` | `bool` | Optional, Computed | Default `true` | None | Static constant default. |
| `merge_window_hours` | `int64` | Optional, Computed | Default `3` | `>= 1`; `<= 24` while `merge_enabled` is `true` | Static constant default. |
| `max_investigation_attempts` | `int64` | Optional, Computed | Default `3` | `>= 1` | Maps to `maxAutomatedInvestigationAttempts` (static default). |
| `created_at` | `string` | Computed | `UseStateForUnknown()` | None | Server-recorded UTC creation timestamp. |

## Data Source Schema

- **`data.sreagent_response_plan`:** `name` (Required), plus Computed
  attributes covering every resource attribute above.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors in [README.md](README.md), including
  preserving unmodeled server keys (such as platform-specific filter settings
  and `owningTeams`) on `Update`.
- Defaults `display_name` to `name` via plan modifier when omitted, and uses
  static defaults for `enabled` (`true`), `agent_mode` (`"autonomous"`),
  `merge_enabled` (`true`), `merge_window_hours` (`3`), and
  `max_investigation_attempts` (`3`).
- Does not model a response plan start delay. The public incident filter write
  API does not support `investigationStartDelaySeconds` above `0` on public
  incident platforms. The unit-test mock rejects that key on `PUT`.
- `ValidateConfig` rejects combining `title_contains` with
  `title_contains_all`/`title_contains_any` and rejects `target_resource*` on
  non-`AzMonitor` platforms. It also rejects `service_now` on other platforms,
  an empty `service_now` object, and `impacted_service` together with
  `service_now.assignment_groups`.
- Hides the `impactedService` value that the server derives from ServiceNow
  filters. `impacted_service` stays null when assignment groups are set or when
  the server returns 32 zeros.
- Writes `incidentTypes` and never the legacy `incidentType` field. Falls back
  to `incidentType` and `owningTeamId` on read.

## Observed Server Behavior (Verified 2026-12-14, Updated 2026-12-23)

- `PUT` performs full replacement of modeled fields while preserving
  `createdAt` and returning the stored `IncidentFilter` envelope directly.
- On 2026-12-23, a `PUT` with only `incidentTypes` stored the list, and `GET`
  returned the first entry as `incidentType`. A `PUT` without either field
  cleared both.
- Response plan names are matched case-sensitively.
- `updatedAt`, `etag`, `isSelectable`, and `configurationWarning` are excluded
  from managed state because they mutate across `PUT`/`GET` calls or mirror
  other fields.
- On 2026-12-17 and 2026-12-18, `PUT` with
  `properties.investigationStartDelaySeconds` returned HTTP `400` because the
  incident filter write view has no member for that JSON property.
  `GET` does not return the key. Provider
  v0.1.1 sent it on every `PUT` through a static default of `0`, so every
  create failed. The provider removed `investigation_start_delay_seconds`
  until start delay is available for public incident platforms.
- `PUT` with `agentMode: "autonomous"` requires
  `Microsoft.App/agents/threads/approve/action`, whatever mode the agent runs
  in, and returns HTTP `403` without it. `SRE Agent Administrator` grants it.
- The server accepts and stores the retired `readonly` mode and runs it as
  `review`. The provider accepts it with a deprecation warning.
- `incident_platform` must match the incident management platform configured
  on the agent (for example `PagerDuty`, `ServiceNow`, or `AzMonitor`). The
  data plane rejects a mismatched platform with HTTP `400`.
- ServiceNow filters were verified on 2026-12-23 on an agent configured for
  ServiceNow. Unset filters come back as `""` or `[]`, and omitting a filter on
  `PUT` clears it.
- The server sets `impactedService` to the first assignment group and discards
  a different value sent in the same request. When other ServiceNow filters are
  set without groups or an impacted service, it returns
  `00000000000000000000000000000000`. Clearing every filter resets it to `""`.
- HTTP `400` covers ServiceNow filters on another platform, `sys_id` values
  mixed with display names, a comma in a group name when more than one group is
  set, duplicate groups that differ only by case, and values made of only `^`
  or control characters.
- Linked instruction handlers (`/api/v2/extendedAgent/incidentHandlers`) are
  not modeled because the route is not available.
