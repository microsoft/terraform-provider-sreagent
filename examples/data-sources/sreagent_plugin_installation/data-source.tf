data "sreagent_plugin_installation" "incident_triage" {
  name = "contoso-plugins_incident-triage"
}

output "plugin_source_commit" {
  value = data.sreagent_plugin_installation.incident_triage.source_commit
}
