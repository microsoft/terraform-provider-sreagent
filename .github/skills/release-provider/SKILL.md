---
name: release-provider
description: Procedure for cutting and publishing a SemVer release of registry.terraform.io/microsoft/sreagent.
---

# Release `microsoft/sreagent`

1. Confirm `Test`, `CodeQL`, and `Dependency Graph` succeeded on `origin/main`,
   open Dependabot/Code Scanning/Secret Scanning alert counts are 0, and
   GitHub detects `MIT` on `LICENSE`.
2. Run local checks:
   ```sh
   go run -C tools ./cmd/providertool check -deps
   goreleaser check
   ```
3. Confirm the repository is public, the `release` GitHub environment has
   `GPG_PRIVATE_KEY` and `PASSPHRASE`, and `terraform-registry-manifest.json`
   declares protocol `6.0`.
4. In a release preparation pull request, batch the changelog fragments and
   review the notes:
   ```sh
   go run -C tools ./cmd/providertool changelog -version vX.Y.Z -batch
   ```
   This writes `.changes/vX.Y.Z.md` and deletes the fragments it includes.
   `release.yml` passes that file to GoReleaser as the release body.
5. Push an annotated SemVer tag:
   ```sh
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin vX.Y.Z
   ```
6. Wait for `.github/workflows/release.yml` to build the draft GitHub Release
   (`.goreleaser.yml` sets `release.draft: true`).
7. Verify the `.zip` archives, `_SHA256SUMS` (13 lines: the 12 `.zip` archives
   and `_manifest.json`, with no `.sbom.json` entries), `_SHA256SUMS.sig`,
   `_manifest.json`, and SBOMs, then publish the draft release so the
   Terraform Public Registry indexes `vX.Y.Z`.
8. Open and merge the `chore/post-release-vX.Y.Z` pull request from the branch
   pushed automatically by `.github/workflows/post-release.yml` (link in its
   Actions job summary). If running manually, refresh the schema compatibility
   baseline from the new tag, delete any stale entries in
   `schema/exceptions.json`, and merge the result:
   ```sh
   go run -C tools ./cmd/providertool schema-diff -write -ref vX.Y.Z
   go run -C tools ./cmd/providertool schema-diff
   ```
