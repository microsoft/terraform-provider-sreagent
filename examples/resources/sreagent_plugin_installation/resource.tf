resource "sreagent_plugin_marketplace" "contoso_plugins" {
  name        = "contoso-plugins"
  source_type = "github"
  source_url  = "contoso/sre-plugins"
  description = "Shared Contoso SRE Agent plugin catalog."
}

resource "sreagent_plugin_installation" "incident_triage" {
  marketplace_name = sreagent_plugin_marketplace.contoso_plugins.name
  plugin_name      = "incident-triage"
  auto_update      = true
}
