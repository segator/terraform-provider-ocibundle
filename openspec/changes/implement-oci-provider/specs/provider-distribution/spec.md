# Provider distribution

## Purpose

Make the provider consumable through normal Terraform and OpenTofu installation, with repeatable development builds, signed release artifacts, and executable behavioral specifications.

## ADDED Requirements

### Requirement: Standalone provider binary
The provider SHALL use protocol version 6 with source address `segator/ocibundle`. A compiled provider SHALL work without Go, Node, Python, Docker, Flux CLI, or crane CLI installed on the consumer. Build, examples and documentation SHALL describe credentials, state contents, and lifecycle limitations.

#### Scenario: Local development installation
- **WHEN** the provider is built and installed through a local filesystem mirror
- **THEN** Terraform and OpenTofu SHALL initialize and exercise its lifecycle against a local registry.

### Requirement: Signed releases
A version tag SHALL trigger a release workflow that builds Linux, macOS and Windows binaries for amd64 and arm64, creates checksums, and signs the checksum file with a configured GPG key. The workflow SHALL fail when the signing secret is missing. Registry registration and a first public release SHALL NOT be claimed until performed.

#### Scenario: Publish a release
- **WHEN** a semantic version tag is pushed with signing secrets configured
- **THEN** the workflow SHALL upload platform ZIPs, the registry manifest, checksums and their signature to GitHub Releases.

### Requirement: Executable functional validation
The repository SHALL retain OpenSpec requirements and scenarios, validate them in CI, and verify create, no-op, update, import, missing-artifact recovery, collision, authentication failure, computed input and retention behavior through a real CLI and local OCI registry. A unit-test suite SHALL NOT be introduced in this initial implementation.

#### Scenario: Verify a change
- **WHEN** CI runs
- **THEN** specification validation, Go checks and real provider integration scenarios SHALL run before a release can be prepared.
