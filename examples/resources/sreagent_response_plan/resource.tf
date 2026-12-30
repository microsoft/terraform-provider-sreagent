resource "sreagent_subagent" "incident_investigator" {
  name                = "incident-investigator"
  handoff_description = "Investigate Sev1 API alerts."
  instructions        = "Inspect API gateway metrics, container logs, and recent deployments."
}

# incident_platform must match the incident management platform configured on
# the agent (PagerDuty, ServiceNow, or AzMonitor). A mismatch fails with HTTP 400.
resource "sreagent_response_plan" "sev1_api_alerts" {
  name                       = "sev1-api-alerts"
  display_name               = "Sev1 API Alerts"
  incident_platform          = "AzMonitor"
  handling_agent             = sreagent_subagent.incident_investigator.name
  agent_mode                 = "review"
  enabled                    = true
  priorities                 = ["Sev0", "Sev1"]
  title_contains             = "api-gateway"
  title_not_contains         = ["synthetic", "canary"]
  impacted_service           = "checkout-api"
  target_resource_type       = "Microsoft.App/containerApps"
  merge_enabled              = true
  merge_window_hours         = 3
  max_investigation_attempts = 3
}

resource "sreagent_response_plan" "pagerduty_triage" {
  name               = "pagerduty-triage"
  display_name       = "PagerDuty High Urgency"
  incident_platform  = "PagerDuty"
  handling_agent     = "meta_agent"
  agent_mode         = "autonomous"
  priorities         = ["P1", "P2"]
  title_contains_all = ["checkout", "error"]
  title_contains_any = ["eu-west", "us-east"]
}

resource "sreagent_response_plan" "servicenow_network" {
  name              = "servicenow-network"
  display_name      = "ServiceNow Network Incidents"
  incident_platform = "ServiceNow"
  handling_agent    = sreagent_subagent.incident_investigator.name
  agent_mode        = "review"

  service_now = {
    assignment_groups = ["Database", "Network Operations"]
    category          = "network"
    urgency           = "1"
    custom_fields = {
      u_region = "west"
    }
  }
}
