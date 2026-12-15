data "sreagent_link_tools" "all" {}

output "link_tool_names" {
  value = [for t in data.sreagent_link_tools.all.link_tools : t.name]
}
