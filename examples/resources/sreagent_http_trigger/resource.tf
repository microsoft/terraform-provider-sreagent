resource "sreagent_http_trigger" "alert_webhook" {
  name         = "alert-webhook"
  agent_prompt = "Investigate the attached alert payload, check recent Azure deployments, and summarize probable root cause."
  description  = "Inbound webhook for monitoring alert triage."
  agent        = "incident-investigator"
  agent_mode   = "review"
  model_tier   = "GeneralPurpose"
}

resource "sreagent_http_trigger" "deployment_check" {
  name         = "deployment-check"
  agent_prompt = "Verify service health and error rates after the rollout payload arrives."
  description  = "Read-only post-deployment verification webhook."
  agent_mode   = "readonly"
}

output "alert_webhook_url" {
  value = sreagent_http_trigger.alert_webhook.trigger_url
}
