data "sreagent_builtin_agent" "incident_triage" {
  name = "azsre_incident_triage"
}

output "incident_triage_instructions" {
  value     = data.sreagent_builtin_agent.incident_triage.instructions
  sensitive = true
}
