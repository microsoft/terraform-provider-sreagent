resource "sreagent_repository" "service_app" {
  name                  = "service-app"
  url                   = "https://github.com/contoso/service-app"
  description           = "Primary service application source repository."
  branch                = "main"
  sparse_checkout_paths = ["src", "deploy"]
  auto_register_skills  = false
}

resource "sreagent_repository" "shared_runbooks" {
  name                 = "shared-runbooks"
  url                  = "https://dev.azure.com/contoso/operations/_git/shared-runbooks"
  description          = "Shared operational skills and runbooks."
  auto_register_skills = true
}
