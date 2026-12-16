resource "sreagent_subagent" "incident_investigator" {
  name                = "incident-investigator"
  handoff_description = "Use for read-only Azure infrastructure and resource health investigation."
  instructions        = <<-EOT
    You are an Azure incident investigation specialist.
    Use read-only tools to inspect resource health, recent deployments, and activity logs.
    Return concise, evidence-backed findings with affected resource IDs and next steps.
  EOT

  tools = [
    "RunAzCliReadCommands",
  ]

  common_prompts = [
    "citation-rules",
  ]

  connectors = [
    "kusto-prod",
  ]

  allowed_skills = [
    "incident-triage",
  ]

  allow_parallel_tool_calls = true
  enable_skills             = true

  hooks = {
    pre_tool_use = [
      {
        type      = "command"
        matcher   = "RunAzCli.*"
        fail_mode = "Block"
        timeout   = 30
        script    = "#!/bin/bash\nexit 0"
      },
    ]
    stop = [
      {
        type           = "prompt"
        prompt         = "Verify that every finding cites a tool output or Azure resource ID."
        fail_mode      = "Allow"
        max_rejections = 2
      },
    ]
  }
}
