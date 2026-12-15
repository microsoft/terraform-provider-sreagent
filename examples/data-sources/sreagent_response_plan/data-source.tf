data "sreagent_response_plan" "sev1_api_alerts" {
  name = "sev1-api-alerts"
}

output "sev1_api_alerts_agent" {
  value = data.sreagent_response_plan.sev1_api_alerts.handling_agent
}
