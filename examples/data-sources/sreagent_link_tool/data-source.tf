data "sreagent_link_tool" "service_runbook" {
  name = "service-runbook-link"
}

output "runbook_template" {
  value = data.sreagent_link_tool.service_runbook.template
}
