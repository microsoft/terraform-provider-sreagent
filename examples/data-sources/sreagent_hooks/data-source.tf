data "sreagent_hooks" "all" {}

output "hook_names" {
  value = [for h in data.sreagent_hooks.all.hooks : h.name]
}
