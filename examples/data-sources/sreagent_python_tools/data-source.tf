data "sreagent_python_tools" "all" {}

output "python_tool_names" {
  value = [for t in data.sreagent_python_tools.all.python_tools : t.name]
}
