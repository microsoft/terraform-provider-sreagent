variable "certs_dir" {
  type        = string
  description = "Local directory that holds the PEM files of the private CA."
}

# Trust the private CA that issues certificates for internal services.
resource "sreagent_trusted_ca_certificate" "internal" {
  host_pattern = "*.internal.contoso.com"

  certificates = [
    file("${var.certs_dir}/contoso-root-ca.pem"),
    file("${var.certs_dir}/contoso-issuing-ca.pem"),
  ]
}
