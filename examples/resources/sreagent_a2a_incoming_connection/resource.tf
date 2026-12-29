# Preview resource: requires `preview = true` in the `provider "sreagent"` block (or `SREAGENT_PREVIEW=true`).
resource "sreagent_a2a_incoming_connection" "orchestrator" {
  tenant_id           = "11111111-1111-1111-1111-111111111111"
  object_id           = "22222222-2222-2222-2222-222222222222"
  handler             = "meta_agent"
  caller_display_name = "Incident Orchestrator"
  enabled             = true

  managed_identity_reference = {
    type        = "userAssigned"
    resource_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/ops-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/orchestrator-mi"
  }
}
