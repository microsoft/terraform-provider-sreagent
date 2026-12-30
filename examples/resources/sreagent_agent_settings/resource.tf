resource "sreagent_agent_settings" "default" {
  custom_instructions = "Always cite the runbook section used during triage and summarize impacted resources."

  tool_permissions = {
    allow = ["RunAzCliReadCommands"]
    ask   = ["RunAzCliWriteCommands"]
    deny  = ["UploadKnowledgeDocument"]
  }

  approval_expiration = {
    enabled               = true
    expiration_in_minutes = 30
  }

  tool_statuses = {
    MitigateIncident = true
  }
}
