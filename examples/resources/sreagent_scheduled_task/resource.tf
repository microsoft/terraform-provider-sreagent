resource "sreagent_scheduled_task" "daily_health_digest" {
  name                 = "daily-health-digest"
  cron_expression      = "0 9 * * 1-5"
  agent_prompt         = "Summarize Azure resource health events and open alerts from the last 24 hours."
  description          = "Weekday morning resource health summary."
  enabled              = true
  agent_mode           = "review"
  start_time           = "2026-07-01T00:00:00Z"
  end_time             = "2026-12-31T23:59:59Z"
  max_executions       = 130
  notification_channel = "ops-digest"
}

resource "sreagent_scheduled_task" "paused_audit" {
  name            = "weekly-policy-audit"
  cron_expression = "0 6 * * 1"
  agent_prompt    = "Check subscription policy compliance and list non-compliant resources."
  description     = "Weekly compliance audit, created paused until sign-off."
  enabled         = false
  agent_mode      = "readonly"
}
