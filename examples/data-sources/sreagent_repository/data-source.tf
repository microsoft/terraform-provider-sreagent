data "sreagent_repository" "service_app" {
  name = "service-app"
}

output "repository_clone_status" {
  value = data.sreagent_repository.service_app.clone_status
}
