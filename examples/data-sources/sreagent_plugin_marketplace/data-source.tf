data "sreagent_plugin_marketplace" "contoso_plugins" {
  name = "contoso-plugins"
}

output "plugin_marketplace_clone_status" {
  value = data.sreagent_plugin_marketplace.contoso_plugins.clone_status
}
