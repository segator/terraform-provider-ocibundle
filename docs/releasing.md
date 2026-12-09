# Releasing and registry registration

Release preparation creates a reviewable PR. Merging that PR triggers verified, signed publication to GitHub Releases and a clean Terraform Registry installation check. See the [verification record](verification.md#first-public-release) for the first completed release. Local development and integration tests use an isolated filesystem mirror.

## Distribution

The release workflow uploads these assets to **GitHub Releases** in `segator/terraform-provider-ocibundle`:

- Provider ZIPs for Linux, macOS and Windows, on amd64 and arm64.
- `terraform-provider-ocibundle_<version>_manifest.json` declaring protocol 6.
- `terraform-provider-ocibundle_<version>_SHA256SUMS` and its detached GPG signature.

The Terraform/OpenTofu registries index provider metadata and release downloads. Provider binaries are not uploaded to GHCR. OCI **bundles produced by the provider** go to the registry configured by the consumer; these are a separate artifact type.

## Release pull requests

Release Please runs on main after the full CI workflow succeeds. It maintains a version/changelog PR; the first version is `0.1.0`. Leave that PR open until consumer validation is complete. Dependabot PRs only update dependencies and are unrelated to release preparation.

Enable **Settings → Actions → General → Allow GitHub Actions to create and approve pull requests** so the workflow token can create the release PR. The workflow does not approve or merge it. No personal access token is required.

Merging the release PR creates a version tag and a **draft** GitHub release. The workflow explicitly calls signed publication because a tag created by `GITHUB_TOKEN` does not trigger another workflow. Publication checks out that exact tag, runs the Go/spec/security checks and Terraform/OpenTofu integrations, uploads all assets, then publishes the release. A final job installs the exact version from Terraform Registry in a clean directory with a direct-only CLI configuration, validates it and reads its schema. It waits up to ten minutes for indexing and fails if installation is unavailable; no local mirror fallback is used.

Bot-created release PRs do not trigger the ordinary PR workflow with the default token. Main is verified before release preparation, and the exact release ref is verified again before publication.

## First release

1. Review the initial API and the functional verification record. `make release-check` builds an unsigned snapshot locally; it does not publish.
2. Provision a provider-release GPG signing key. Keep it separate from registry credentials. Terraform Registry's publishing documentation currently requires an RSA or DSA key; use an appropriate RSA key.
3. Configure GitHub Actions secrets `GPG_PRIVATE_KEY` (ASCII-armored private key) and `PASSPHRASE`. The workflow fails if the private key is absent. Register only its **public** key with the provider registries.
4. Merge the reviewed Release Please PR only after consumer validation and signing setup. This starts the verified, signed publication flow. Creating the release PR alone does not publish anything.
5. Complete one-time public Registry onboarding in HCP Terraform: claim the `segator` namespace, register the public signing key, and select this public GitHub repository. The namespace is managed in the `segator-oss` HCP Terraform organization. Registration can happen before the first release; the Registry indexes subsequent published releases automatically. If indexing or onboarding exceeds the installation check timeout, rerun only the failed installation job after registration; do not republish assets.
6. Request inclusion in the OpenTofu registry following its current provider-submission process. Terraform Registry registration does not by itself prove OpenTofu registration.
7. Verify a clean initialization, validation and provider schema retrieval for each claimed public installation path. OpenTofu can already install this release using the explicit source `registry.terraform.io/segator/ocibundle`; this does not imply registration in `registry.opentofu.org`.

## Retry or manual tagging

If publication fails, the release remains draft. After fixing the cause, run **Actions → Release → Run workflow** on main with the existing tag, for example `v0.1.0`. The workflow rejects non-version tags, checks out the existing tag and refuses to replace a published release. A manually pushed version tag also starts the same publication workflow.

Do not replace an already published version's assets. Publish a new version instead. A future transfer of the GitHub repository or registry namespace requires a deliberate distribution migration; it is not an implicit provider-source rename.

References: [Terraform provider publishing](https://developer.hashicorp.com/terraform/registry/providers/publishing), [OpenTofu registry](https://github.com/opentofu/registry), [GoReleaser](https://goreleaser.com/), [Release Please Action](https://github.com/googleapis/release-please-action).
