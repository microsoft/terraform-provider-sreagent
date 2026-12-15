data "sreagent_repositories" "all" {}

output "repository_names" {
  value = [for r in data.sreagent_repositories.all.repositories : r.name]
}
