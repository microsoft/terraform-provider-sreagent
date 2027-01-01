data "sreagent_gitlab_auth" "current" {}

output "gitlab_token_expires_on" {
  value = data.sreagent_gitlab_auth.current.expires_on
}
