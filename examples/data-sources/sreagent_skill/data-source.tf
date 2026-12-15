data "sreagent_skill" "incident_triage" {
  name = "incident-triage"
}

output "skill_description" {
  value = data.sreagent_skill.incident_triage.description
}
