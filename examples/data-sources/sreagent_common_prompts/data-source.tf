data "sreagent_common_prompts" "all" {}

output "common_prompt_names" {
  value = [for item in data.sreagent_common_prompts.all.common_prompts : item.name]
}
