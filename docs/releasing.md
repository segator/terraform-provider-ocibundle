# Releasing and registry registration

No public release or registry registration is performed by preparing this repository. Local builds and integration work through an isolated filesystem mirror.

## Distribution

The release workflow uploads these assets to **GitHub Releases** in `segator/terraform-provider-ocibundle`:

- Provider ZIPs for Linux, macOS and Windows, on amd64 and arm64.
- `terraform-provider-ocibundle_<version>_manifest.json` declaring protocol 6.
- `terraform-provider-ocibundle_<version>_SHA256SUMS` and its detached GPG signature.

The Terraform/OpenTofu registries index provider metadata and release downloads. Provider binaries are not uploaded to GHCR. OCI **bundles produced by the provider** go to the registry configured by the consumer; these are a separate artifact type.

## First release

1. Review the initial API and the functional verification record. `make release-check` builds an unsigned snapshot locally; it does not publish.
2. Provision a provider-release GPG signing key. Keep it separate from registry credentials. Terraform Registry's publishing documentation currently requires an RSA or DSA key; use an appropriate RSA key.
3. Configure GitHub Actions secrets `GPG_PRIVATE_KEY` (ASCII-armored private key) and `PASSPHRASE`. The workflow fails if the private key is absent. Register only its **public** key with the provider registries.
4. Commit reviewed changes and push a semantic version tag, for example `v0.1.0`. The release workflow runs the validation workflow before building and signing assets.
5. Publish `segator/ocibundle` through the Terraform Registry UI, selecting this public GitHub repository and the signing key.
6. Request inclusion in the OpenTofu registry following its current provider-submission process. Terraform Registry registration does not by itself prove OpenTofu registration.
7. Verify a clean `terraform init` and `tofu init` against the real registries and released checksums before declaring the provider publicly available.

Do not replace an already published version's assets. Publish a new version instead. A future transfer of the GitHub repository or registry namespace requires a deliberate distribution migration; it is not an implicit provider-source rename.

References: [Terraform provider publishing](https://developer.hashicorp.com/terraform/registry/providers/publishing), [OpenTofu registry](https://github.com/opentofu/registry), [GoReleaser](https://goreleaser.com/).
