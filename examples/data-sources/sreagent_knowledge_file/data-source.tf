data "sreagent_knowledge_file" "architecture" {
  name = "contoso-architecture.md"
}

output "knowledge_file_last_modified_at" {
  value = data.sreagent_knowledge_file.architecture.last_modified_at
}
