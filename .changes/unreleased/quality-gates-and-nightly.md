---
kind: internal
---
Add a schema compatibility gate against the last release, a model and schema
parity test, changelog fragments for release notes, and a sweeper for leftover
test objects. The nightly acceptance job now runs live tests in parallel
against a dedicated agent through GitHub OIDC and reports per-package counts.
