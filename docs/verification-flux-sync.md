# Flux sync verification (unreleased)

Verified locally on 2026-12-09 with a locally compiled provider. No release was
published and no existing cluster was modified by these integration suites.

| Check | Result |
| --- | --- |
| Go formatting, vet, module verification and build | Passed |
| OpenSpec strict validation | Passed |
| govulncheck | No vulnerabilities found |
| actionlint | Passed |
| Linux amd64 and macOS arm64 builds | Passed |
| Existing artifact suite, OpenTofu 1.10.8 and Terraform 1.15.3 | Passed |
| Flux sync suite, OpenTofu 1.10.8 and Terraform 1.15.3 | Passed against separate fresh kind clusters |

The Flux suites used kind 0.31.0, Kubernetes 1.35.0, Flux 2.8.7 source/kustomize
controllers and Distribution registry 3.0.0. They exercised the compiled provider
through real CLI operations, with isolated filesystem mirrors and synthetic local
cluster credentials. The ambient kubeconfig was deliberately invalid.

Observed behaviors in both CLIs:

- A saved initial plan succeeded while the Kubernetes cluster did not exist and
  the explicit connection was unknown.
- Applying that plan created the local cluster, installed Flux, published the
  artifact, created both objects and waited for their exact revision and Ready.
- A subsequent plan was empty.
- Explicit infrastructure checks completed with an unready excluded product.
  All-resource checks and an unhealthy selected object failed at the deadline;
  restoring the valid health boundary recovered.
- The fixture uses a short root timeout: an earlier in-flight Flux reconciliation
  can retain its previous timeout until it finishes. The provider correctly failed
  rather than accepting stale success when this initially exceeded its deadline.
- Manual source URL/root path edits appeared in plans and were repaired without
  replacing either UID. An incompatible digest selector was removed; an unrelated
  annotation was preserved.
- Changed artifact content was reconciled and the rendered ConfigMap changed.
- Deleting either object was repaired without replacing its surviving peer.
- A wrong digest and invalid root path failed within their configured deadlines;
  earlier success was not accepted. Recorded identities survived failure and a
  corrected apply recovered.
- A failed initial Create was tainted by Terraform. Retry replaced the pair and
  preserved the deployed child ConfigMap UID through Orphan deletion policy.
- Recovery converged despite an older lastHandledReconcileAt marker: desired
  fields, exact revision and current-generation Ready govern success. This fixes
  the false timeout found by the initial Linux CI runs.
- Unowned objects were refused by default, then explicitly adopted without
  replacing UIDs.
- Pausing the existing API server made plan fail. Restoring it returned an empty
  plan; the outage was not treated as an empty install.
- A saved destroy plan refused to delete a root replaced after planning. After a
  new refresh, normal destroy removed the pair and Orphan retained the ConfigMap.

The local runtime checks ran on macOS arm64. The CI matrix runs the same suites on
Linux amd64 before release publication. Cross-compilation alone is not evidence
of execution on a target platform.

These generic tests prove the provider's source/root lifecycle, not the readiness
contract of any particular product's nested Kustomizations. A consumer must define
that contract so an earlier stackgroup does not wait on configuration delivered by
a later one. No cloud-cluster clean-install claim is made from the local fixture.

## Provider configuration and variable inheritance

The full Terraform and OpenTofu kind suites also passed with the provider-level
Kubernetes connection. They verify the initial saved plan, the default
flux-system namespace, ConfigMap substitution with inline overrides, and a
variable inherited from a separate unready Kustomization. Updating that source
was detected during refresh and propagated on apply. Retargeting the provider to
a different endpoint was rejected before accessing it. The downstream existing
cluster plan passed with the locally compiled provider.
