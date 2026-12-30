variable "docs_dir" {
  type        = string
  description = "Local directory that holds the knowledge documents to upload."
}

resource "sreagent_knowledge_file" "architecture" {
  name        = "contoso-architecture.md"
  description = "Service map, dependencies, and data flow for the Contoso app."
  content     = file("${var.docs_dir}/contoso-architecture.md")
}

resource "sreagent_knowledge_file" "escalation_policy" {
  name    = "escalation-policy"
  content = <<-EOT
    # Escalation Policy

    1. Page the on-call engineer for Sev0 and Sev1 incidents.
    2. Escalate to the service owner after 30 minutes without mitigation.
  EOT

  # file_name sets the name shown in the portal and selects content_type (text/markdown).
  file_name = "escalation-policy.md"
}

resource "sreagent_knowledge_file" "operations_guide" {
  name           = "operations-guide"
  file_name      = "operations-guide.pdf"
  content_base64 = filebase64("${var.docs_dir}/operations-guide.pdf")
}
