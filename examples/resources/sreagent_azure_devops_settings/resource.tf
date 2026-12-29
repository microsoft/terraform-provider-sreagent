# Terraform enables omitted tool groups, even if they were previously disabled.
resource "sreagent_azure_devops_settings" "default" {
  test_plans = false
  wiki       = false
}
