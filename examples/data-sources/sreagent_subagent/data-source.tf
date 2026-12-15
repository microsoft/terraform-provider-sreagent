data "sreagent_subagent" "incident_investigator" {
  name = "incident-investigator"
}

output "subagent_handoff_description" {
  value = data.sreagent_subagent.incident_investigator.handoff_description
}
