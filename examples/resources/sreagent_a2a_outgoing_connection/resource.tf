# Preview resource: requires `preview = true` in the `provider "sreagent"` block (or `SREAGENT_PREVIEW=true`).
resource "sreagent_a2a_outgoing_connection" "peer" {
  name           = "peer-reliability-agent"
  description    = "Delegate checkout service diagnostics to the peer reliability agent."
  agent_card_url = "https://peer-agent.swedencentral.azuresre.ai/.well-known/agent-card.json"
  enabled        = true

  managed_identity = {
    type  = "client_id"
    value = "33333333-3333-3333-3333-333333333333"
  }
}
