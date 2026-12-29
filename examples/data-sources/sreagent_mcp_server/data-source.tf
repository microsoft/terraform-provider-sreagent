data "sreagent_mcp_server" "microsoft_learn" {
  name = "microsoft-learn"
}

output "microsoft_learn_tools_visible_to_meta_agent" {
  value = data.sreagent_mcp_server.microsoft_learn.tools_visible_to_meta_agent
}
