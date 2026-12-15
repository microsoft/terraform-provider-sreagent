data "sreagent_python_tool" "error_rate" {
  name = "calc-error-rate"
}

output "python_tool_timeout" {
  value = data.sreagent_python_tool.error_rate.timeout_seconds
}
