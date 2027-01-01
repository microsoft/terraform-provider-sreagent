variable "gitlab_token" {
  type        = string
  description = "GitLab service account token with the read_api and read_repository scopes."
  sensitive   = true
  ephemeral   = true
}

resource "sreagent_gitlab_auth" "default" {
  pat_wo         = var.gitlab_token
  pat_wo_version = 1
}
