# Import trusted CA certificates by their host pattern. Quote patterns that contain a wildcard.
terraform import sreagent_trusted_ca_certificate.internal "*.internal.contoso.com"
