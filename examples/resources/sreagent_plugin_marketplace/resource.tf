resource "sreagent_plugin_marketplace" "contoso_plugins" {
  name        = "contoso-plugins"
  source_type = "github"
  source_url  = "contoso/sre-plugins"
  description = "Shared Contoso SRE Agent plugin catalog."

  owner = {
    name  = "Contoso Platform Team"
    email = "platform@contoso.example"
  }
}

resource "sreagent_plugin_marketplace" "ado_plugins" {
  name        = "ado-plugins"
  source_type = "git-url"
  source_url  = "https://dev.azure.com/contoso/operations/_git/sre-plugins"
  description = "Azure DevOps plugin catalog for operations teams."
}
