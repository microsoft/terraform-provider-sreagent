resource "sreagent_skill" "incident_triage" {
  name          = "incident-triage"
  description   = "Guides initial triage for Azure resource health alerts."
  skill_content = <<-EOT
    # Incident Triage

    1. Inspect recent resource health and activity status with read-only Azure CLI commands.
    2. Correlate deployment events from the last two hours.
    3. Summarize findings with affected resources and remediation options.
  EOT

  tools = [
    "RunAzCliReadCommands",
  ]

  additional_files = [
    {
      file_path = "references/checklist.md"
      content   = "- Verify regional health\n- Check recent rollouts"
    },
    {
      file_path = "references/runbook.md"
      content   = file("${path.module}/files/runbook.md")
    },
  ]
}
