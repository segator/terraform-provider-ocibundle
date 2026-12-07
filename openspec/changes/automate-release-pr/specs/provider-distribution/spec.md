## ADDED Requirements

### Requirement: Reviewable version preparation
Conventional commits on main SHALL create or update a release pull request containing the proposed version and changelog. Preparing that pull request SHALL NOT publish a provider release. The initial proposed version SHALL be 0.1.0.

#### Scenario: Prepare the first release
- **WHEN** a releasable commit reaches main and no release exists
- **THEN** automation SHALL open a 0.1.0 release pull request without publishing binaries.


### Requirement: Released provider installation
After publication, automation SHALL verify the exact released version installs from the public Terraform Registry using a clean directory and direct-only CLI configuration. It SHALL validate the configuration and retrieve the provider schema. Registry indexing retries SHALL be bounded, and failures SHALL fail the workflow rather than fall back to a local binary.

#### Scenario: Consume published binaries
- **WHEN** a signed release has been indexed by Terraform Registry
- **THEN** a clean Terraform initialization SHALL download that exact version, validate its configuration and expose the artifact resource schema.

## MODIFIED Requirements

### Requirement: Signed releases
Merging a release pull request or pushing a semantic version tag SHALL trigger verification and publication of Linux, macOS and Windows binaries for amd64 and arm64 with signed checksums. Missing signing configuration SHALL fail publication. A release SHALL remain draft until all assets are uploaded. Registry registration and a first public release SHALL NOT be claimed until performed.

#### Scenario: Publish a release
- **WHEN** a release pull request is merged or a semantic version tag is pushed with signing secrets configured
- **THEN** the workflow SHALL verify the provider, upload platform ZIPs, the registry manifest, checksums and their signature, then publish the GitHub release.

#### Scenario: Signing is not configured
- **WHEN** publication is requested without the signing private key
- **THEN** the workflow SHALL fail and SHALL NOT publish an unsigned release.
