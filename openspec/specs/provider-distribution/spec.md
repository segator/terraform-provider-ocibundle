# Provider distribution

## Purpose

Make the provider consumable through normal Terraform and OpenTofu installation, with repeatable development builds, signed release artifacts, and executable behavioral specifications.

## Requirements

### Requirement: Standalone provider binary
The provider SHALL use protocol version 6 with source address `segator/ocibundle`. A compiled provider SHALL work without Go, Node, Python, Docker, Flux CLI, or crane CLI installed on the consumer. Build, examples and documentation SHALL describe credentials, state contents, and lifecycle limitations.

#### Scenario: Local development installation
- **WHEN** the provider is built and installed through a local filesystem mirror
- **THEN** Terraform and OpenTofu SHALL initialize and exercise its lifecycle against a local registry.

### Requirement: Reviewable version preparation
Conventional commits on main SHALL create or update a release pull request containing the proposed version and changelog. Preparing that pull request SHALL NOT publish a provider release. The initial proposed version SHALL be 0.1.0.

#### Scenario: Prepare the first release
- **WHEN** a releasable commit reaches main and no release exists
- **THEN** automation SHALL open a 0.1.0 release pull request without publishing binaries.

### Requirement: Signed releases
Merging a release pull request or pushing a semantic version tag SHALL trigger verification and publication of Linux, macOS and Windows binaries for amd64 and arm64 with signed checksums. Missing signing configuration SHALL fail publication. A release SHALL remain draft until all assets are uploaded. Registry registration and a first public release SHALL NOT be claimed until performed.

#### Scenario: Publish a release
- **WHEN** a release pull request is merged or a semantic version tag is pushed with signing secrets configured
- **THEN** the workflow SHALL verify the provider, upload platform ZIPs, the registry manifest, checksums and their signature, then publish the GitHub release.

#### Scenario: Signing is not configured
- **WHEN** publication is requested without the signing private key
- **THEN** the workflow SHALL fail and SHALL NOT publish an unsigned release.

### Requirement: Executable functional validation
The repository SHALL retain OpenSpec requirements and scenarios, validate them in CI, and verify create, no-op, update, import, missing-artifact recovery, collision, authentication failure, computed input and retention behavior through a real CLI and local OCI registry. A unit-test suite SHALL NOT be introduced in this initial implementation.

#### Scenario: Verify a change
- **WHEN** CI runs
- **THEN** specification validation, Go checks and real provider integration scenarios SHALL run before a release can be prepared.

### Requirement: Released provider installation
After publication, automation SHALL verify the exact released version installs from the public Terraform Registry using a clean directory and direct-only CLI configuration. It SHALL validate the configuration and retrieve the provider schema. Registry indexing retries SHALL be bounded, and failures SHALL fail the workflow rather than fall back to a local binary.

#### Scenario: Consume published binaries
- **WHEN** a signed release has been indexed by Terraform Registry
- **THEN** a clean Terraform initialization SHALL download that exact version, validate its configuration and expose the artifact resource schema.
