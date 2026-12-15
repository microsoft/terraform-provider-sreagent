data "sreagent_kusto_tool" "recent_errors" {
  name = "query-recent-errors"
}

output "kusto_query" {
  value = data.sreagent_kusto_tool.recent_errors.query
}
