---
applyTo: "**/*_test.go"
---

# SRE Agent Testing Standards

This file covers testing patterns specific to the Azure SRE Agent provider.
Schema, import, and registration conformance checks run automatically in
`internal/provider/conformance_test.go`.

## Test Tiers

- **`TestUnit_*`:** Fast offline tests run by `go test ./...`. Use
  `resource.UnitTest` against an in-process `httptest.Server`, share
  `internal/testhelp/providertest` for mock credentials and millisecond retry
  backoffs, and reuse `internal/testhelp/contract.RunLifecycleContract`.
- **`TestAcc_*`:** Live integration tests run with `TF_ACC=1` against a real
  agent using `SREAGENT_ENDPOINT` or ARM discovery variables. Prefix live test
  objects with `tfacc-` and verify cleanup in `CheckDestroy`.

## SRE Agent Scenarios to Cover

- **Lifecycle contract:** Create, empty re-plan, in-place Update, Import with
  `ImportStateVerify`, out-of-band drift reconciliation, out-of-band 404 delete
  recovery, immutable key Replace, and `CheckDestroy`. Every `Config` step in
  `terraform-plugin-testing` already fails on a non-empty post-apply plan, with
  and without refresh, so do not follow a step with `contract.EmptyPlanStep` for
  the same config. Use it only for a different but equivalent config or after
  a step that skips that check (`ImportStatePersist`, `PlanOnly`,
  `ExpectNonEmptyPlan`, or `ExpectError`).
- **Pre-flight GET on Create:** Seed an existing resource and assert `Create`
  fails with an import hint and zero `PUT` calls.
- **Unmodeled property preservation on Update:** Verify unmodeled server keys
  (such as portal-configured fields) survive `Update` `PUT` while read-only and
  ownership metadata are excluded.
- **HTML 200 and HTML 404 guards:** Return HTML on both HTTP 200 and HTTP 404
  and verify `Read` returns `ErrRouteUnavailable` without dropping state.
- **External ownership on all resources:** Seed ownership markers
  (`sourcePluginInstallation`, `workspacePath`, `sourceCodeRepo`, plus
  `isBuiltIn`/`isSystem` on subagents), confirm non-destroy updates fail, and
  confirm `terraform destroy` succeeds with zero remote `DELETE` calls and
  leaves the remote object intact.
- **Pagination, strict envelopes, and empty bodies:** Test multi-page
  `nextLink`, loop/limit guards, unknown object envelopes without
  `value`/`values`, and empty HTTP 200 `GET` bodies in
  `internal/provider/client/`.
