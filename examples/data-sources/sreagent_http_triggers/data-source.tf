data "sreagent_http_triggers" "all" {}

output "http_trigger_urls" {
  value = { for t in data.sreagent_http_triggers.all.http_triggers : t.name => t.trigger_url }
}
