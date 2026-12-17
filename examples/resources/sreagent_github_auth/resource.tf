# Recommended: Bring-your-own GitHub App with an Azure Key Vault signing key
# (supported on github.com and GitHub Enterprise Cloud <tenant>.ghe.com).
resource "sreagent_github_auth" "ghe_app" {
  name                          = "contoso_ghe_com"
  auth_type                     = "GitHubApp"
  client_id                     = "Iv1.0123456789abcdef"
  private_key_secret_uri        = "https://contoso-kv.vault.azure.net/keys/github-app-signing"
  key_vault_managed_identity_id = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/kv-reader"
}

# Not recommended (legacy or short-lived workflows only): GitHub Personal Access Token
# using Terraform 1.11+ write-only attributes. Prefer GitHubApp authentication above.
# The PAT is never stored in Terraform plan or state; increment pat_wo_version to rotate.
variable "github_pat" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "sreagent_github_auth" "org_pat" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = var.github_pat
  pat_wo_version = 1

  scope = {
    github_domain        = "github.com"
    organization_or_user = "contoso"
  }
}
