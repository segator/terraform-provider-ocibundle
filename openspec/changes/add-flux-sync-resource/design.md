# Design

## Context

The existing provider publishes artifacts only. The caller currently uses dynamic-schema Kubernetes manifests for the Flux pair; that requires an existing API and CRDs at plan time. The user explicitly approved extending the provider with a separate synchronization resource, changing the former cluster-orchestration exclusion only for this bounded responsibility.

## Goals / Non-Goals

- Plan first creation offline, then connect using resolved resource inputs during apply.
- Manage exactly the source/root pair; preserve the standalone artifact lifecycle.
- Do not provision clusters, install controllers, discover registry routing or manage all descendants directly.

## Decisions

- Use a static Terraform schema and fixed Flux v1 REST resource paths through client-go. No API discovery occurs during schema, validation or plan.
- Keep host, CA and authentication on the resource, allowing unknown outputs from cluster creation. Support explicit token, certificate pair or exec plugin, with verified HTTPS and no ambient kubeconfig. Sensitive authentication data stored in state is documented; exec is preferable for renewable credentials.
- Apply provider-managed fields with server-side apply. Reserve deterministic owner and reconciliation annotations. Read populates managed configuration fields and readiness into state so plans show manual edits and trigger repair. Unknown or absent status never counts as success.
- Mark names, namespace and cluster host as replacement boundaries. Record source/root UIDs; check ownership on writes and UIDs on deletes. Persist partial state on errors. Deleting a root honors its native deletionPolicy; the generic default is Orphan.
- Existing objects are adopted through explicit `adopt_existing = true`; this supplies the resource-scoped connection without putting credentials in an import ID or introducing a second provider-level cluster connection. CLI import is not supported in this initial resource. Retrying provider-owned objects needs no adoption flag.
- Wait source first, then root, using one operation deadline and actionable condition reasons. With no explicit health-check list, set root wait=true. With a list, set wait=false and native healthChecks to that list (Flux ignores healthChecks when wait=true). This is an explicit health boundary, not a bypass of root readiness. Read does not wait: unready/drifted objects become a corrective plan, while network/auth failures fail closed.
- Test real Kubernetes/Flux using a fresh kind cluster and real CLIs, including a saved plan produced before cluster creation with unknown connection inputs. Test fixture bootstrap commands are outside the runtime provider.

## Risks / Trade-offs

- Two remote objects cannot be transactional: persist successful identities and recover after errors.
- Exec plugins are executable user configuration: never construct a shell command or inherit kubeconfig; invoke only the explicitly configured credential plugin via client-go.
- A Kubernetes client dependency increases binary size: build both Linux amd64 and macOS arm64 before release.
- Root Ready does not prove recursive freshness or application behavior: document the exact wait contract.
- Existing-resource refresh requires cluster connectivity; offline planning applies only to first creation.

## Migration Plan

The consumer draft has not applied the old source/root resources. Replace those draft declarations directly, retain existing Git migration guards, and test with a local provider override. Existing external source/root pairs can opt into adoption after releasing the prior owner. Do not publish or merge a release in this task.

The user confirmed that an infrastructure stackgroup waits for infrastructure and the later product stackgroup waits for the product. Consumer core/root checks must omit product-config and product application health until the product owner runs.
