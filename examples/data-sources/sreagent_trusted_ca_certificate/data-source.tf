data "sreagent_trusted_ca_certificate" "internal" {
  host_pattern = "*.internal.contoso.com"
}

output "internal_ca_expiry" {
  value = {
    for cert in data.sreagent_trusted_ca_certificate.internal.certificate_details :
    cert.thumbprint => cert.not_after
  }
}
