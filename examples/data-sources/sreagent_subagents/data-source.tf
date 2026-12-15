data "sreagent_subagents" "all" {}

output "subagent_names" {
  value = [for s in data.sreagent_subagents.all.subagents : s.name]
}
