data "sreagent_skills" "all" {}

output "skill_names" {
  value = [for s in data.sreagent_skills.all.skills : s.name]
}
