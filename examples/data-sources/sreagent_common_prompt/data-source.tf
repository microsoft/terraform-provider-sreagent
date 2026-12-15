data "sreagent_common_prompt" "citation_guidelines" {
  name = "citation-guidelines"
}

output "citation_guidelines_prompt" {
  value = data.sreagent_common_prompt.citation_guidelines.prompt
}
