data "sreagent_plugin_marketplaces" "all" {}

output "plugin_marketplace_names" {
  value = [for m in data.sreagent_plugin_marketplaces.all.plugin_marketplaces : m.name]
}
