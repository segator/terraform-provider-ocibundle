## Purpose

Manage a Flux source and root as one Terraform resource while allowing a fresh cluster to be provisioned during the same apply.

## ADDED Requirements

### Requirement: Offline initial planning
A new `ocibundle_flux_sync` SHALL plan without contacting Kubernetes, including when its connection is unknown. Lifecycle operations SHALL use the explicit provider connection, never ambient kubeconfig. Existing resources SHALL refresh against their recorded cluster; authentication and connectivity failures SHALL fail refresh rather than imply absence.

#### Scenario: New cluster
- **WHEN** the resource has no state and the cluster endpoint and credentials are unknown
- **THEN** plan SHALL succeed without Kubernetes access and apply SHALL use the resolved connection.

#### Scenario: Existing cluster unavailable
- **WHEN** a managed resource cannot be refreshed because its API is unavailable
- **THEN** plan SHALL fail and SHALL NOT propose recreating the resource as if absent.

### Requirement: Paired reconciliation
The resource SHALL create or update one OCIRepository and one root Kustomization. It SHALL wait for the requested tag/digest, matching managed fields and Ready for current generations. Previous success SHALL NOT satisfy a new revision. API/CRD startup and transient errors SHALL retry within a bounded timeout. Root readiness SHALL NOT be described as proof of all application functionality.

#### Scenario: Revision update
- **WHEN** the artifact changes while Flux still reports an earlier successful revision
- **THEN** apply SHALL wait for the new source and root revision or fail at timeout.

#### Scenario: An earlier request marker remains after convergence
- **WHEN** managed fields, exact revision and current-generation Ready match but lastHandledReconcileAt retains an earlier request
- **THEN** synchronization SHALL succeed without treating that historical marker as a completion token.

### Requirement: Drift and missing-object recovery
Refresh SHALL detect changes to provider-managed source/root fields and missing objects. A subsequent plan SHALL show corrective changes, and apply SHALL restore configuration. Fields owned by other actors outside this resource's managed fields SHALL be preserved. Updates SHALL NOT replace object identities unnecessarily.

#### Scenario: Manual edit
- **WHEN** an operator edits the source URL or root path
- **THEN** plan SHALL display those differences and apply SHALL restore the configured values.

#### Scenario: One object deleted
- **WHEN** only the source or root is deleted
- **THEN** plan and apply SHALL restore the missing object without deleting the survivor.

### Requirement: Ownership and partial failure
The resource SHALL record object identities after successful writes, including when a later readiness step fails. It SHALL recover idempotently and require explicit adoption of existing unowned objects. Deletion SHALL check UIDs, delete the root before the source, and honor the configured Flux deletion policy, defaulting to Orphan for child resources. CLI import SHALL be documented as unsupported; adoption SHALL be the supported transfer mechanism.

#### Scenario: Readiness failure and retry
- **WHEN** objects were written but reconciliation times out
- **THEN** the resource SHALL report failure, preserve tracked identities, and allow a corrected apply to converge.

#### Scenario: Initial creation fails after root application
- **WHEN** readiness fails during the initial Create and Terraform marks the resource tainted
- **THEN** the next apply SHALL replace the source/root pair while the default Orphan policy preserves child resource identities.

#### Scenario: Existing root adoption
- **WHEN** existing objects are present and adoption is enabled
- **THEN** apply SHALL adopt their configured fields without uninstalling them or changing their UIDs.

#### Scenario: Safe deletion
- **WHEN** destroy finds that a recorded object UID was replaced after refresh
- **THEN** it SHALL refuse to delete the replacement.

### Requirement: Explicit health boundary
The root SHALL wait for all managed objects by default. When an explicit health-check list is supplied, it SHALL wait only for those checks using native Flux healthChecks with wait=false. The provider SHALL still require exact root revision and current-generation Ready, and SHALL detect changes to the health-check configuration.

#### Scenario: Product installed later
- **WHEN** infrastructure checks are healthy but a product Kustomization outside the selected checks is not ready
- **THEN** the infrastructure root SHALL complete without claiming product readiness.

#### Scenario: Selected component unhealthy
- **WHEN** a selected health-check object is not healthy
- **THEN** the root SHALL not complete successfully until it recovers or the operation times out.

### Requirement: Provider-scoped connection and namespace
The resource SHALL use the Kubernetes connection on its configured provider alias.
It SHALL default the namespace to `flux-system`. A registry-only provider alias
SHALL work independently of Kubernetes bootstrap. Refresh and apply SHALL refuse
to use a different endpoint for an existing resource. Version 0.1.1 resource-level
connection inputs SHALL remain usable and be deprecated in favor of provider setup.

#### Scenario: Initial provider connection is unresolved
- **WHEN** cluster bootstrap is planned in the same apply and the provider endpoint is unknown
- **THEN** initial planning SHALL succeed and apply SHALL use the resolved endpoint.

### Requirement: Flux substitution references
The resource SHALL pass ordered ConfigMap and Secret references to Flux `postBuild.substituteFrom`.
It SHALL retain the existing inline substitutions. Flux SHALL resolve data in the root namespace,
using existing Flux precedence and optional-reference rules. Terraform SHALL track references only.

#### Scenario: Existing ConfigMap variable
- **WHEN** the root references a ConfigMap in its namespace
- **THEN** Flux SHALL substitute values from it while Terraform records only its identity.

### Requirement: Inherit existing Flux inline variables
The resource MAY reference a different Kustomization in the same namespace as
its source for inline variables. Apply SHALL require that object's
spec.postBuild.substitute map and overlay explicitly configured substitutions.
Its Ready condition SHALL NOT gate this read. Existing-resource refresh SHALL
compare the effective variables with the managed root and plan correction.

#### Scenario: An independent platform root publishes variables
- **WHEN** a platform Kustomization publishes inline variables and its own inventory is unready
- **THEN** the managed root SHALL inherit the variables and be able to reconcile using its own artifact.

#### Scenario: The platform changes an inherited value
- **WHEN** an inherited value changes on the source Kustomization
- **THEN** Terraform refresh SHALL detect that change and apply SHALL update the managed root.
