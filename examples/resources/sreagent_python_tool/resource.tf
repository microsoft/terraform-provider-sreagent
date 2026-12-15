resource "sreagent_python_tool" "error_rate" {
  name            = "calc-error-rate"
  description     = "Calculate HTTP error percentage from total and failed request counts."
  timeout_seconds = 60
  tool_mode       = "Auto"

  parameters = [
    {
      name        = "total_requests"
      type        = "integer"
      description = "Total number of requests observed in the time window."
      required    = true
    },
    {
      name        = "failed_requests"
      type        = "integer"
      description = "Number of failed requests observed in the time window."
      required    = true
    },
  ]

  function_code = <<-EOT
    def main(total_requests: int, failed_requests: int):
        rate = (failed_requests / total_requests) * 100.0 if total_requests > 0 else 0.0
        return {"error_rate_percent": round(rate, 4)}
  EOT
}

resource "sreagent_python_tool" "arm_summary" {
  name            = "summarize-arm-tags"
  description     = "Query Azure Resource Manager metadata using the agent managed identity."
  timeout_seconds = 90
  dependencies    = ["requests>=2.31.0"]
  auth_enabled    = true
  auth_scopes     = ["https://management.azure.com/.default"]
  tool_mode       = "Manual"

  function_code = <<-EOT
    def main():
        return {"status": "ready"}
  EOT
}
