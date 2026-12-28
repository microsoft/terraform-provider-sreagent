resource "sreagent_builtin_agent" "incident_triage" {
  name                = "azsre_incident_triage"
  custom_instructions = <<-EOT
    Include the affected Azure resource ID in every summary.
    Treat incidents on subscriptions tagged env=prod as Sev2 or higher.
  EOT
  allow_as_subagent   = true
}
