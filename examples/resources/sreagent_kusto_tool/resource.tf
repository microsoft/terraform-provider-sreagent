resource "sreagent_kusto_tool" "recent_errors" {
  name        = "query-recent-errors"
  description = "Query recent error logs for a service from Azure Data Explorer."
  connector   = "telemetry-kusto"
  database    = "ServiceTelemetry"
  query       = "ServiceLogs | where Service == '{service}' and Level == 'Error' | take {limit}"
  tool_mode   = "Auto"

  parameters = [
    {
      name        = "service"
      type        = "string"
      description = "Name of the target service."
      required    = true
    },
    {
      name        = "limit"
      type        = "integer"
      description = "Maximum number of rows to return."
      required    = false
    },
  ]
}
