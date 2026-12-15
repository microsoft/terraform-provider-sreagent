resource "sreagent_common_prompt" "citation_guidelines" {
  name   = "citation-guidelines"
  prompt = "Always cite the runbook section, Azure resource ID, and metric time range in every finding."
}
