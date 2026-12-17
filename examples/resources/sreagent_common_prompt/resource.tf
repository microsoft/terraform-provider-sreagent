resource "sreagent_common_prompt" "citation_guidelines" {
  name   = "citation-guidelines"
  prompt = <<-EOT
    When reporting investigation findings:
    - Cite the exact runbook section or query used.
    - Include the affected Azure resource ID and metric time range in UTC.
    - Separate observed evidence from recommended next steps.
  EOT
}
