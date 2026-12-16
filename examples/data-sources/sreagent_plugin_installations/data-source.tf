data "sreagent_plugin_installations" "all" {}

output "plugin_installation_names" {
  value = [for p in data.sreagent_plugin_installations.all.plugin_installations : p.name]
}
