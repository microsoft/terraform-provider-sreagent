data "sreagent_azure_devops_settings" "current" {}

output "azure_devops_pipelines_enabled" {
  value = data.sreagent_azure_devops_settings.current.pipelines
}
