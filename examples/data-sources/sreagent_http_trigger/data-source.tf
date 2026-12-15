data "sreagent_http_trigger" "alert_webhook" {
  name = "alert-webhook"
}

output "alert_webhook_url" {
  value = data.sreagent_http_trigger.alert_webhook.trigger_url
}
