data "sreagent_scheduled_tasks" "all" {}

output "scheduled_task_names" {
  value = [for t in data.sreagent_scheduled_tasks.all.scheduled_tasks : t.name]
}
