# Preview data source: requires `preview = true` in the `provider "sreagent"` block (or `SREAGENT_PREVIEW=true`).
data "sreagent_a2a_outgoing_connection" "peer" {
  name = "peer-reliability-agent"
}
