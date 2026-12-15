data "sreagent_agent_settings" "current" {}

output "agent_approval_expiration_enabled" {
  value = data.sreagent_agent_settings.current.approval_expiration.enabled
}

output "agent_tool_statuses" {
  value = data.sreagent_agent_settings.current.tool_statuses
}
