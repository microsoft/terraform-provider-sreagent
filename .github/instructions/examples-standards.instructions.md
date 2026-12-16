---
applyTo: "examples/**"
excludeAgent: "code-review"
---

# Terraform Example Standards

`tfplugindocs` embeds `examples/` into `docs/`, and `providertool check`
validates every example directory against the built provider binary.

- Keep every `resource.tf` and `data-source.tf` formatted and valid under
  `terraform fmt -check` and `terraform validate`.
- Use synthetic identifiers (`contoso`, `ops-rg`, `my-sre-agent`,
  `00000000-0000-0000-0000-000000000000`). Never include real Azure IDs,
  endpoints, or tokens.
- Pass Terraform 1.11+ write-only `*_wo` secrets via variables paired with
  `*_wo_version`, never as inline literals.
- Include a runnable `import.sh` in every `examples/resources/<type>/` folder.
- Run `go run -C tools ./cmd/providertool check -fix` after editing examples.
