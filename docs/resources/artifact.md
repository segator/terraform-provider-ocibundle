---
page_title: "ocibundle_artifact Resource"
description: "Publish a deterministic bundle of rendered UTF-8 files to an OCI registry."
---

# ocibundle_artifact

Packages rendered files into one gzip-compressed tar layer and publishes a content-derived tag. It uses Flux's config and content media types; Flux CLI is not used by the provider.

```hcl
resource "ocibundle_artifact" "example" {
  repository = "team/gitops/cluster-a"
  files = {
    "kustomization.yaml" = yamlencode({ resources = ["namespace.yaml"] })
    "namespace.yaml"     = file("${path.module}/resources/namespace.yaml")
  }
  annotations = {
    "org.opencontainers.image.title" = "Cluster A GitOps"
  }
}
```

## Inputs

| Attribute | Required | Default | Description |
| --- | --- | --- | --- |
| `repository` | Yes | — | Relative OCI path inside the configured registry. No tag/digest. |
| `files` | Yes | — | Map of canonical relative POSIX paths to UTF-8 contents. At least one file. |
| `annotations` | No | `{}` | User OCI manifest annotations. Included in identity. |
| `retain_on_delete` | No | `true` | Retain the current artifact when the resource is destroyed. |

Paths cannot be absolute, contain traversal, backslashes, colons or control characters, or overlap as both a file and directory. Contents are limited to 32 MiB across 10,000 files; annotations to 64 KiB. No executable files, symlinks or binary-file mode is supported. All archive entries are regular files with mode `0644`.

The annotations `io.ocibundle.*`, `org.opencontainers.image.revision`, and `org.opencontainers.image.created` are reserved. Creation time is intentionally fixed at the Unix epoch for reproducibility; it is not the publication time.

## Computed outputs

| Attribute | Meaning |
| --- | --- |
| `id` | `registry/repository:sha256-<content_hash>` |
| `content_hash` | SHA-256 of Go's canonical sorted-key JSON encoding of `{files, annotations}`. |
| `tag` | `sha256-<content_hash>`. Known during plan when all inputs are known. |
| `digest` | OCI manifest digest. Computed on publication/refresh. |
| `repository_url` | `oci://registry/repository` |
| `reference` | `oci://registry/repository@sha256:<manifest digest>` |

The manifest digest and content hash are different: the former includes archive/config encoding. Do not compute the content tag independently in another tool; consume the resource outputs. Saved state holds the full files map for normal Terraform diffing. Content changed by an upstream resource may remain unknown until apply.

## Refresh, updates and destroy

Refresh verifies the tracked tag's manifest against the expected bundle. An explicit missing-manifest/repository response makes a normal plan propose recreation. Authentication and transport failures fail the operation. Unexpected content at an existing tag is an error.

Updates retain previous artifacts, including when `retain_on_delete = false`. Destroy with retention disabled deletes the current **digest** and verifies removal of the tracked tag; registry aliases of that digest may also be removed. This resource does not implement registry-wide garbage collection.

A successful apply confirms origin-registry publication. It does not assert Flux readiness, validate Kubernetes manifests or wait for regional replication.

## Import

Only artifacts created in this provider's versioned format can be imported. Import recovers files and user annotations through a bounded in-memory archive reader; files are never extracted to disk. Retention defaults to true after import.

```sh
terraform import ocibundle_artifact.example \
  registry.example.com/team/gitops/cluster-a:sha256-<64-lowercase-hex-characters>
```

Use the actual full content tag, not the placeholder above. Configuration must match the imported files/annotations to obtain an empty plan. Arbitrary images and historical Flux CLI artifacts are not supported imports.
