# Resource Contract Specification: `sreagent_a2a_incoming_connection`

> **Preview:** `sreagent_a2a_incoming_connection`,
> `data.sreagent_a2a_incoming_connection`, and
> `data.sreagent_a2a_incoming_connections` are preview features and require
> `preview = true` in the `provider "sreagent"` block (or
> `SREAGENT_PREVIEW=true`).

`sreagent_a2a_incoming_connection` manages an approved incoming Agent-to-Agent
(A2A) caller connection on an Azure SRE Agent data-plane instance. Its companion
data sources are `data.sreagent_a2a_incoming_connection` (singular) and
`data.sreagent_a2a_incoming_connections` (plural list).

Shared transport, pre-flight GET on Create, unmodeled-key preservation on
Update, HTML/404 guards, external-ownership protection, pagination, and retry
rules are defined in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/a2aIncomingConnections` |
| Read | `GET /api/v2/extendedAgent/a2aIncomingConnections/{callerKey}` |
| Create / Update | `PUT /api/v2/extendedAgent/a2aIncomingConnections/{callerKey}` (`type: "A2AIncomingConnection"`) |
| Delete | `DELETE /api/v2/extendedAgent/a2aIncomingConnections/{callerKey}` |

The provider uses the declarative extension envelope routes
rather than the interactive ETag-guarded `/api/v2/a2a/incoming-connections` routes
so desired-state `PUT` and `DELETE` work cleanly without interactive `If-Match`
ETag contention.

### JSON Payload Shape

```json
{
  "name": "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222",
  "type": "A2AIncomingConnection",
  "properties": {
    "caller": {
      "tenantId": "11111111-1111-1111-1111-111111111111",
      "objectId": "22222222-2222-2222-2222-222222222222",
      "managedIdentityReference": {
        "type": "userAssigned",
        "resourceId": "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/ops-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/caller-mi"
      }
    },
    "handler": "SREAgent",
    "callerDisplayName": "Orchestrator Agent",
    "enabled": true
  }
}
```

## Resource Schema (`sreagent_a2a_incoming_connection`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Computed | `UseStateForUnknown()` | None | Server-derived canonical key `<tenant_id>_<object_id>`, used as the import ID. |
| `tenant_id` | `string` | Required | `RequiresReplace()` | Lowercase non-nil UUID | Calling principal's Microsoft Entra tenant ID. |
| `object_id` | `string` | Required | `RequiresReplace()` | Lowercase non-nil UUID | Calling principal's Microsoft Entra object ID. |
| `handler` | `string` | Optional, Computed | Default `"SREAgent"` | Non-blank, max 128 chars | Agent handling incoming A2A requests. Must allow top-level invocation when `enabled = true`. |
| `caller_display_name` | `string` | Optional | None | Non-blank, max 128 chars, no control chars or line separators | Optional label shown in A2A settings and conversation history. |
| `enabled` | `bool` | Optional, Computed | Default `true` | None | Disabling denies new requests and access to existing tasks. |
| `managed_identity_reference` | `object` | Optional | None | `type` in `systemAssigned`/`userAssigned`; Azure resource ID validated against `type` | Optional Azure managed identity resource reference for the calling principal. |

## Data Source Schemas

- `data.sreagent_a2a_incoming_connection` takes Required `name` (`<lowercase_tenant_id>_<lowercase_object_id>`) and returns all resource attributes as Computed.
- `data.sreagent_a2a_incoming_connections` takes no inputs and returns `a2a_incoming_connections`, sorted deterministically by `name`.

## Provider Behavior (Unit-Tested)

- **Preview gate:** `ModifyPlan` (on non-destroy modifying plans), `Create`,
  `Update`, and both companion data sources (`Read`) require `preview = true`
  in the provider block (`SREAGENT_PREVIEW=true`). When preview is disabled,
  planning fails immediately with zero HTTP requests. Destroying a resource
  that is already in Terraform state remains permitted when `preview = false`.
- **Empty HTTP 404 hint:** When the A2A route returns HTTP `404` with an empty
  body (indicating A2A is disabled on the target SRE Agent instance), `Create`,
  `Update`, and data-source `Read` include an actionable hint noting that A2A
  must be enabled on the target instance; resource `Read` preserves normal 404
  state removal while emitting a warning with the same hint.

## Observed Server Behavior (Verified 2026-12-15)

- Verified against the data-plane A2A incoming connection contract:
  - `callerKey` is strictly 73 lowercase characters (`<tenantId>_<objectId>`).
  - Maximum 100 incoming connections per agent.
  - `managedIdentityReference.type` must be `"systemAssigned"` or `"userAssigned"`;
    `"userAssigned"` requires a 9-segment `Microsoft.ManagedIdentity/userAssignedIdentities`
    resource ID.
  - No secrets or credentials are accepted or stored.
- Live probe on the test agent (`2026-12-15`): `GET /api/v1/feature/status`
  reported `"a2a": false` (A2A disabled on this test instance), and
  both `GET /api/v2/extendedAgent/a2aIncomingConnections` and
  `GET /api/v2/a2a/incoming-connections` returned HTTP `404` with
  `Cache-Control: no-store` and `Content-Length: 0` (distinct from unknown
  routes which return HTTP `200` `text/html`). Unit tests validate the full
  data-plane contract, and acceptance tests probe the route and skip cleanly
  when A2A is disabled.
