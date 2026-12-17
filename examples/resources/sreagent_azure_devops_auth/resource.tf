# Recommended: Managed Identity authentication (with optional federated identity credentials).
resource "sreagent_azure_devops_auth" "contoso_mi" {
  name      = "contoso"
  auth_type = "ManagedIdentity"
  identity  = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/ado-reader"
}

# Not recommended (legacy workflows only): Personal Access Token using Terraform 1.11+
# write-only attributes. Prefer ManagedIdentity authentication above.
# The PAT is never stored in Terraform plan or state; increment pat_wo_version to rotate.
variable "ado_pat" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "sreagent_azure_devops_auth" "fabrikam_pat" {
  name           = "fabrikam"
  auth_type      = "Pat"
  pat_wo         = var.ado_pat
  pat_wo_version = 1
}
