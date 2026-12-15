resource "sreagent_link_tool" "service_runbook" {
  name        = "service-runbook-link"
  description = "Build a direct link to the service runbook for a given service and Azure region."
  template    = "https://docs.contoso.com/runbooks/{service}?region={region}"
  tool_mode   = "Auto"

  parameters = [
    {
      name        = "service"
      type        = "string"
      description = "Name of the target service."
      required    = true
    },
    {
      name        = "region"
      type        = "string"
      description = "Azure region slug (for example eastus2)."
      required    = false
    },
  ]
}
