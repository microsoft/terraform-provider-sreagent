data "sreagent_scheduled_task" "daily_health_digest" {
  name = "daily-health-digest"
}

output "scheduled_task_status" {
  value = data.sreagent_scheduled_task.daily_health_digest.status
}
