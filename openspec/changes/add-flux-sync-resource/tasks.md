# Tasks

## 1. Resource

- [x] 1.1 Implement and document the static Flux sync resource, explicit connection, paired lifecycle, drift refresh and bounded wait; verify with go vet/build and schema validation.

- [x] 1.2 Implement and document explicit root health checks; verify schema and compilation.

## 2. Functional integration

- [x] 2.1 Add and run real Terraform/OpenTofu kind/Flux scenarios covering offline initial plan, create, update, no-op, manual edits, missing objects, failed readiness recovery, adoption and deletion; document the executed results.

- [x] 2.2 Verify selected health checks succeed with an unready excluded product, while all-resource checks fail; run through Terraform and OpenTofu.

- [x] 2.3 Verify a failed initial Create is tainted and its retry preserves child UIDs with Orphan, in both CLIs.

## 3. Consumer and distribution checks

- [x] 3.1 Document downstream wiring and verify a local-provider plan of the existing consumer without applying corporate infrastructure.
- [x] 3.2 Run existing artifact integrations, make check, strict OpenSpec validation and Linux amd64/macOS arm64 builds; open a review PR without publishing a release.

## 4. Provider configuration and ConfigMap references

- [x] 4.1 Verify provider-scoped Kubernetes bootstrap and the cross-cluster refresh guard with Terraform and OpenTofu.
- [x] 4.2 Verify ConfigMap substitution, inline precedence and the default namespace against real Flux.
- [ ] 4.3 Validate the downstream Instance wiring with the compiled provider.
- [ ] 4.4 Verify inherited inline values and refresh after changes with both CLIs.
