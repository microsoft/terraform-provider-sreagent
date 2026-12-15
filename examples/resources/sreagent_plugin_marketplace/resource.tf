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

# Optional: private GitHub marketplace with a Terraform 1.11+ write-only PAT override.
variable "marketplace_pat" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "sreagent_plugin_marketplace" "private_plugins" {
  name        = "private-plugins"
  source_type = "github"
  source_url  = "contoso-private/sre-plugins"
  description = "Private GitHub plugin catalog authenticated with a write-only PAT."

  credentials = {
    auth_method    = "pat"
    pat_wo         = var.marketplace_pat
    pat_wo_version = 1
  }
}
