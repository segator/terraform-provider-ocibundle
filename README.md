# OCI Bundle Terraform Provider

Publish rendered text files as deterministic OCI artifacts that Flux can consume. Artifact publication uses native Go without subprocesses, Docker login, kubeconfig or Flux CLI. The optional Flux synchronization resource uses an explicit Kubernetes connection and may invoke an explicitly configured authentication plugin.

**Status:** [v0.1.0 is published](https://github.com/segator/terraform-provider-ocibundle/releases/tag/v0.1.0) and available from the [Terraform Registry](https://registry.terraform.io/providers/segator/ocibundle/latest). Release Please prepares version PRs; merging one runs verification, publishes signed binaries, and checks installation from the public registry.

```mermaid
flowchart LR
    A[Terraform inputs] --> B[templatefile / yamlencode]
    B --> C[ocibundle_artifact]
    C --> D[OCI registry]
    D --> E[Flux OCIRepository]
    E --> F[Root Kustomization]
    F --> H[Child Kustomizations / HelmReleases]
    G[ocibundle_flux_sync - unreleased] --> E
    G --> F
```

The released `ocibundle_artifact` owns **C → D** and confirms publication at the **origin registry**. The unreleased `ocibundle_flux_sync` additionally manages **E + F** and waits for their exact revision and configured health checks. Rendering, credentials, cluster creation and Flux installation remain with the caller.

## Example

Run `terraform init` to install the signed release. With OpenTofu, use the explicit source `registry.terraform.io/segator/ocibundle` and run `tofu init`; onboarding in the separate OpenTofu Registry is pending. Both installation paths have been verified. For contributor builds, see the [local development instructions](docs/development.md).

```hcl
terraform {
  required_providers {
    ocibundle = {
      source  = "segator/ocibundle"
      version = "~> 0.1.0"
    }
  }
}

provider "ocibundle" {
  registry = "registry.example.com"
  # Set OCIBUNDLE_USERNAME and OCIBUNDLE_PASSWORD, or pass explicit
  # username/password values from your existing secret-discovery mechanism.
}

resource "ocibundle_artifact" "gitops" {
  repository = "team/gitops/cluster-a/instance"

  files = {
    "kustomization.yaml" = yamlencode({
      resources = ["namespace.yaml"]
    })
    "namespace.yaml" = yamlencode({
      apiVersion = "v1"
      kind       = "Namespace"
      metadata   = { name = "example" }
    })
  }
}
```

- `repository_url`: `oci://registry.example.com/team/gitops/cluster-a/instance`
- `tag`: `sha256-<hash of files and annotations>`
- `digest`: `sha256:<manifest hash>`
- `reference`: the repository URL pinned by digest.

Use `repository_url` and `digest` (or `tag`) in your separately managed Flux `OCIRepository`. [Examples](examples/) include conditional app selection and Flux wiring.

## Behavior

| Event | Result |
| --- | --- |
| Unchanged files and metadata | No plan changes; refresh reads the registry and performs no writes. |
| File or annotation changes | Plan shows changes; apply publishes a new content tag and retains the old artifact. |
| Identical artifact already exists | Apply adopts it without uploading it again. |
| Tracked artifact disappears | Normal refresh removes it from state; plan proposes recreation. |
| Authentication / TLS / network / generic proxy 404 error | Plan/apply fails; absence is not assumed. |
| Content tag points to unexpected bytes | Error; the provider refuses to overwrite a known collision. |
| Resource destroyed | State removed, artifact retained by default. |
| `retain_on_delete = false` | Destroy deletes the current manifest by digest. Other tags for that digest may also disappear. Older update artifacts remain. |

## Boundaries

- Inputs are a **map of rendered UTF-8 files**. Templates, feature flags and cloud lookups stay in Terraform or the caller. Binary files, symlinks and filesystem scanning are outside this first version.
- Files are kept in state and saved plans so normal plan diffs can show changed content. `sensitive()` redacts display; it does not encrypt state. Protect your backend and registry accordingly.
- Limits: 32 MiB of file contents, 10,000 files, and 64 KiB of user annotations. RPC, memory, backend and plan-display costs still grow with bundle size.
- The tag is content-derived; this resource does not own mutable `latest` tags or historical garbage collection. Configure registry retention to keep anything still consumed by clusters.
- Concurrent writers need separate repository paths, external coordination or registry immutability. OCI registries do not universally support atomic create-if-absent tags.
- Normal refresh checks the tracked manifest. `-refresh=false` or applying an old saved plan cannot notice later registry deletion. Replicated consumers require their own availability/readiness checks.
- Registry endpoint changes are not automatic state migrations. Use a new provider alias/resource for a different registry, then change consumers deliberately.

## Documentation and development

- [Provider configuration](docs/index.md)
- [Artifact resource](docs/resources/artifact.md) · [Flux source/root resource (unreleased)](docs/resources/flux_sync.md)
- [Development and functional checks](docs/development.md) · [Verification record](docs/verification.md)
- [Signed releases and registry registration](docs/releasing.md)
- [Functional specifications](openspec/specs/) · [Implementation change](openspec/changes/implement-oci-provider/)

```sh
mise install
npm ci --ignore-scripts
make check
make spec-check
make integration TF_CLI=tofu
make integration TF_CLI=terraform
```

Integration needs Docker and Flux CLI **on the contributor machine only**. It starts a disposable local Distribution registry, invokes the actual provider through Terraform/OpenTofu, and removes its temporary state and container. No unit-test suite is included.

Licensed under Apache-2.0.

## Flux source/root synchronization (unreleased)

`ocibundle_flux_sync` manages an OCIRepository and root Kustomization together,
plans first creation without an existing Kubernetes API, detects managed-field
drift and waits for the exact artifact revision. See [the resource contract](docs/resources/flux_sync.md).
Artifact publication remains a separate `ocibundle_artifact` resource.
