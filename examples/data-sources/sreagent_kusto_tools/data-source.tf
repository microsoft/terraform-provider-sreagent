data "sreagent_kusto_tools" "all" {}

output "kusto_tool_names" {
  value = [for t in data.sreagent_kusto_tools.all.kusto_tools : t.name]
}
