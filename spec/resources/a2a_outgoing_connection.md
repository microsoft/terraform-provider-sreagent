# Resource Contract Specification: `sreagent_a2a_outgoing_connection`

> **Preview:** `sreagent_a2a_outgoing_connection`,
> `data.sreagent_a2a_outgoing_connection`, and
> `data.sreagent_a2a_outgoing_connections` are preview features and require
> `preview = true` in the `provider "sreagent"` block (or
> `SREAGENT_PREVIEW=true`).

`sreagent_a2a_outgoing_connection` manages an outgoing Agent-to-Agent (A2A)
peer connection on an Azure SRE Agent data-plane instance. Its companion data
sources are `data.sreagent_a2a_outgoing_connection` (singular) and
`data.sreagent_a2a_outgoing_connections` (plural list).

Shared transport, pre-flight GET on Create, HTML/404 guards, external-ownership
protection, pagination, and retry rules are defined in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/a2aOutgoingConnections` |
| Read | `GET /api/v2/extendedAgent/a2aOutgoingConnections/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/a2aOutgoingConnections/{name}` (`type: "A2AOutgoingConnection"`) |
| Delete | `DELETE /api/v2/extendedAgent/a2aOutgoingConnections/{name}` |

The provider uses the declarative extension envelope routes
rather than the interactive ETag-guarded `/api/v2/a2a/outgoing-connections` routes
so desired-state `PUT` and `DELETE` address connections directly by `name`.

### JSON Payload Shape

```json
{
  "name": "peer-reliability-agent",
  "type": "A2AOutgoingConnection",
  "properties": {
    "name": "peer-reliability-agent",
    "description": "Delegate checkout diagnostics to the peer reliability agent.",
    "agentCardUrl": "https://peer-agent.swedencentral.azuresre.ai/.well-known/agent-card.json",
    "enabled": true,
    "authentication": {
      "kind": "managedIdentity",
      "identity": {
        "type": "client_id",
        "value": "33333333-3333-3333-3333-333333333333"
      }
    }
  }
}
```

## Resource Schema (`sreagent_a2a_outgoing_connection`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `^[A-Za-z0-9_-]{1,128}$` | Unique connection name (dots are not permitted by the runtime). |
| `description` | `string` | Required | None | Non-blank | Explains when the agent should delegate work to this peer. |
| `agent_card_url` | `string` | Required | `RequiresReplace()` | Absolute HTTPS DNS URL, default port, no credentials/fragments/dot segments | Immutable after creation on the server (updates reject URL changes). |
| `enabled` | `bool` | Optional, Computed | Default `true` | None | Always serialized explicitly on `PUT` because the runtime requires a non-null boolean. |
| `managed_identity` | `object` | Optional | None | `type` in `client_id`, `mi_res_id`, `principal_id`, `object_id`; non-blank `value` | Optional managed identity selector. Omit to use the agent's default managed identity. |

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
- **Strict JSON contract:** Because the runtime rejects unknown JSON fields on
  outgoing connection properties and authentication objects, `Update` sends
  only the exact modeled properties struct instead of copying forward
  arbitrary unmodeled keys.
- **Immutable `agent_card_url`:** The server derives the connection identity
  from `agentCardUrl` and rejects URL changes on `PUT`, so `agent_card_url`
  carries `RequiresReplace()`.
- **No secrets:** Only Microsoft Entra managed identity (`kind: "managedIdentity"`)
  is supported by the runtime.

## Data Source Schemas

- `data.sreagent_a2a_outgoing_connection` takes Required `name` and returns all resource attributes as Computed.
- `data.sreagent_a2a_outgoing_connections` takes no inputs and returns `a2a_outgoing_connections`, sorted deterministically by `name`.

## Observed Server Behavior (Verified 2026-12-15)

- Verified against the data-plane A2A outgoing connection contract.
- Live probe on the test agent (`2026-12-15`): `GET /api/v1/feature/status`
  reported `"a2a": false` (A2A disabled on this test instance), and
  both `GET /api/v2/extendedAgent/a2aOutgoingConnections` and
  `GET /api/v2/a2a/outgoing-connections` returned HTTP `404` with
  `Cache-Control: no-store` and `Content-Length: 0`. Unit tests validate the
  full data-plane contract, and acceptance tests probe the route and skip
  cleanly when A2A is disabled.
