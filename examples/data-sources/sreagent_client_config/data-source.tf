# ci tier probe
data "sreagent_client_config" "current" {}

output "sre_agent_endpoint" {
  value = data.sreagent_client_config.current.endpoint
}
