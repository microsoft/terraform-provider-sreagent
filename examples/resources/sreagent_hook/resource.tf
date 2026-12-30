resource "sreagent_hook" "post_tool_check" {
  name            = "post-tool-check"
  event_type      = "PostToolUse"
  activation_mode = "always"
  description     = "Flag destructive shell commands after tool execution."
  type            = "prompt"
  prompt          = "Warn if the last tool call looks destructive and suggest a safer read-only alternative."
  matcher         = "RunInTerminal"
  fail_mode       = "Allow"
  timeout         = 30
}

resource "sreagent_hook" "pre_tool_script" {
  name        = "pre-tool-script"
  event_type  = "PreToolUse"
  description = "Validate shell commands before execution using Python."
  type        = "command"
  matcher     = "RunInTerminal"
  fail_mode   = "Allow"
  timeout     = 30
  script      = <<-EOT
    #!/usr/bin/env python3
    import json
    print(json.dumps({"decision": "allow"}))
  EOT
}
