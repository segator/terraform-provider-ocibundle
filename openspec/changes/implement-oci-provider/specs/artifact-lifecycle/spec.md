# Artifact lifecycle

## Purpose

Expose an OCI artifact as a native Terraform/OpenTofu resource with useful plans, safe deletion behavior, and recovery from missing remote content.

## ADDED Requirements

### Requirement: Native plans and publication
The `ocibundle_artifact` resource SHALL accept a repository, rendered file map, optional annotations, and `retain_on_delete` defaulting to true. Plans SHALL show changed file content and compute identity when inputs are known. Unknown file values SHALL defer computation until apply. Publication SHALL occur only during create/update. Computed outputs SHALL include the repository URL, tag, digest, content hash, and digest-pinned reference.

#### Scenario: Initial apply and no-op
- **WHEN** a new bundle is applied and planned again unchanged
- **THEN** the first apply SHALL publish it and the subsequent plan SHALL have no changes or registry writes.

#### Scenario: Computed files
- **WHEN** file contents are unknown during plan
- **THEN** the plan SHALL succeed with unknown computed identity and apply SHALL publish the resolved content.

### Requirement: Remote refresh and immutable identity
Refresh SHALL inspect the tracked tag. An explicit missing-manifest or missing-repository response SHALL remove the resource from refreshed state so a normal plan proposes recreation. A tag pointing to different content SHALL fail rather than overwrite unexpected content. Existing identical artifacts SHALL be adopted without a duplicate push.

#### Scenario: Registry artifact deleted
- **WHEN** the tracked tag is deleted remotely and normal refresh runs
- **THEN** Terraform SHALL plan recreation and apply SHALL restore the same content tag.

#### Scenario: Tag collision
- **WHEN** the desired content tag resolves to another manifest
- **THEN** refresh or apply SHALL fail without replacing that manifest.

### Requirement: Import and retention
Import SHALL accept a full registry/repository content-tag reference and recover files and user annotations from a provider-created artifact with bounded safe parsing. Destroy SHALL retain artifacts by default. Explicit `retain_on_delete = false` SHALL delete only the current expected manifest after checking its digest. Updates SHALL retain older artifacts regardless of this setting. Deletion by digest may affect aliases of that digest and SHALL be documented.

#### Scenario: Import an existing bundle
- **WHEN** a provider-created artifact is imported with matching configuration
- **THEN** its files, metadata and identity SHALL be recovered and the subsequent plan SHALL be empty.

#### Scenario: Remove a resource
- **WHEN** the resource is destroyed with default retention
- **THEN** its Terraform state SHALL be removed and the registry artifact SHALL remain.

#### Scenario: Explicit artifact removal
- **WHEN** retention is false and the tracked digest is still current
- **THEN** destroy SHALL delete that manifest; a concurrent replacement SHALL instead cause an error.
