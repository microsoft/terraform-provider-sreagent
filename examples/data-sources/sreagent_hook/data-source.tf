data "sreagent_hook" "post_tool_check" {
  name = "post-tool-check"
}

output "hook_event_type" {
  value = data.sreagent_hook.post_tool_check.event_type
}
