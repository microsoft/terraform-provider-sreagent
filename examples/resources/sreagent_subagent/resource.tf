resource "sreagent_common_prompt" "citation_rules" {
  name   = "citation-rules"
  prompt = <<-EOT
    Cite the affected Azure resource ID, query output, and UTC time range in every finding.
  EOT
}

resource "sreagent_skill" "incident_triage" {
  name          = "incident-triage"
  description   = "Triage production Azure incidents using read-only diagnostics."
  skill_content = "Inspect resource health, recent deployments, and activity logs before summarizing root cause."
}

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

  # Reference companion resources by .name so Terraform orders creation automatically.
  common_prompts = [
    sreagent_common_prompt.citation_rules.name,
  ]

  connectors = [
    "kusto-prod",
  ]

  allowed_skills = [
    sreagent_skill.incident_triage.name,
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
