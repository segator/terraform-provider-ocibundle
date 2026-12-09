# Initial implementation verification

Verified locally on 2026-12-07, on macOS arm64:

| Check | Result |
| --- | --- |
| Go 1.27.4 formatting, vet, module verification and build | Passed |
| OpenSpec 2.3.0 strict validation | Three specifications and the implementation change passed |
| Terraform 1.15.3 integration | Passed against a disposable Distribution 3.0.0 registry |
| OpenTofu 1.10.8 integration | Passed against a separate disposable Distribution 3.0.0 registry |
| Flux 2.8.7 extraction | Passed for artifacts produced through both CLIs, without kubeconfig or Docker credentials |
| actionlint 1.7.12 | Workflow validation passed |
| govulncheck 1.10.0 | No vulnerabilities found after updating affected dependencies |
| npm audit | Zero vulnerabilities with the locked dependency tree |
| GoReleaser 2.20.5 | Configuration validated; six unsigned snapshot ZIPs and checksums built |

The functional runs covered create/no-op, changed-file diffs, annotation updates, import, remote deletion recovery, collision refusal, authentication failure, generic proxy 404, untrusted TLS rejection, explicit HTTP opt-in, default retention, explicit digest deletion, unknown inputs, larger inline content and unsafe paths. Historical artifacts remained available after updates and current-artifact deletion.

The six release targets were cross-compiled for Linux/macOS/Windows on amd64/arm64. Only macOS arm64 runtime execution was verified locally; CI exercises Linux amd64. At that point, Windows runtime execution, production registry rollout, a public release signature, and Terraform/OpenTofu registry onboarding had not been verified. See the later release record below.

No existing cluster or corporate infrastructure was changed during this implementation. The provider does not claim Flux deployment readiness from a successful publication.

## Release automation validation

On 2026-12-07, after adding Release Please, Go checks/build, strict OpenSpec validation, actionlint, GoReleaser configuration validation and both real CLI integration suites passed again. The release PR and signed publication are separate milestones: signed publication still requires a configured GPG key and an explicitly merged release PR.

## First public release

Verified on 2026-12-09 for [v0.1.0](https://github.com/segator/terraform-provider-ocibundle/releases/tag/v0.1.0), commit `79c58a8fe201b84bcf119d60c47c9e4163299e12`:

| Check | Result |
| --- | --- |
| Release Please creates a version PR before publication | [PR #5](https://github.com/segator/terraform-provider-ocibundle/pull/5) generated, reviewed and merged |
| Main verification and exact-tag verification | Go/spec/security checks and Terraform/OpenTofu integrations passed |
| Automated signing and publication | [Release workflow](https://github.com/segator/terraform-provider-ocibundle/actions/runs/48270712202) published all nine assets |
| Published downloads | Six Linux/macOS/Windows ZIPs, protocol 6 manifest, checksum list and detached signature downloaded from GitHub Releases |
| Checksum and signature verification | All seven payload hashes matched; signature matched fingerprint `EF433712386034EE107B8EEA73A6F88AB88CE4FC` |
| Terraform Registry onboarding | Namespace and public signing key registered; `segator/ocibundle` indexed |
| Clean public-registry installation in CI | Exact version `0.1.0` initialized, validated and exposed `ocibundle_artifact` on Linux amd64 |
| Independent clean public-registry installation locally | Exact version `0.1.0` initialized, validated and exposed `ocibundle_artifact` on macOS arm64 |
| OpenTofu 1.10.8 public installation locally | Exact version `0.1.0` initialized, validated and exposed the artifact schema using `registry.terraform.io/segator/ocibundle` |

All public installation checks used fresh directories and direct-only Terraform CLI configuration, without a development override or filesystem/plugin cache fallback. Terraform reported the published developer signature with key ID `73A6F88AB88CE4FC`.

OpenTofu installation through the explicit Terraform Registry address and integration against the disposable registry both passed. Separate OpenTofu public registry onboarding is not complete. Windows binaries were cross-compiled; Windows runtime behavior and production registry/cluster rollout are not claimed here.
