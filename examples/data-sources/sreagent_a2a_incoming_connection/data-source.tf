# Preview data source: requires `preview = true` in the `provider "sreagent"` block (or `SREAGENT_PREVIEW=true`).
data "sreagent_a2a_incoming_connection" "orchestrator" {
  name = "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222"
}
