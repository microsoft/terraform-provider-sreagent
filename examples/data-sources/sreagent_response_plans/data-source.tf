data "sreagent_response_plans" "all" {}

output "response_plan_agents" {
  value = { for p in data.sreagent_response_plans.all.response_plans : p.name => p.handling_agent }
}
