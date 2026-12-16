resource "sreagent_repository" "service_app" {
  name                  = "service-app"
  url                   = "https://github.com/contoso/service-app"
  description           = "Primary service application source repository."
  branch                = "main"
  sparse_checkout_paths = ["src", "deploy"]
  auto_register_skills  = false
}

variable "nuget_feed_pat" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "sreagent_repository" "shared_runbooks" {
  name                 = "shared-runbooks"
  url                  = "https://dev.azure.com/contoso/operations/_git/shared-runbooks"
  description          = "Shared operational skills and runbooks."
  auto_register_skills = true

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = var.nuget_feed_pat
      pat_wo_version = 1
    }
  ]
}
