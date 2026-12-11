## MODIFIED Requirements

### Requirement: Native plans and publication
The `ocibundle_artifact` resource SHALL accept a repository, rendered file map, optional annotations, and `retain_on_delete` defaulting to true. Plans SHALL show changed file content and compute identity when inputs are known. Unknown file values SHALL defer computation until apply. Publication SHALL occur only during create/update. Computed outputs SHALL include the repository URL, tag, digest, content hash, and digest-pinned reference.

#### Scenario: Initial apply and no-op
- **WHEN** a new bundle is applied and planned again unchanged
- **THEN** the first apply SHALL publish it and the subsequent plan SHALL have no changes or registry writes.

#### Scenario: Computed files
- **WHEN** file contents are unknown during plan
- **THEN** the plan SHALL succeed with unknown computed identity and apply SHALL publish the resolved content.

#### Scenario: Harbor reports a missing repository on first publication
- **WHEN** a manifest lookup returns HTTP 404 with `NOT_FOUND` and an exact `repository <requested repository> not found` message
- **THEN** the provider SHALL treat the requested artifact as absent and attempt publication.
