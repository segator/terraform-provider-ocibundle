---
page_title: "ocibundle Provider"
description: "Publish rendered files as deterministic Flux-compatible OCI artifacts."
---

# ocibundle Provider

Configure a registry endpoint and credentials. Use a provider configuration for registry publication, Kubernetes synchronization, or both. Use aliases when you need independent lifecycles or different endpoints. Registry publication does not read Docker credentials, execute helper programs or contact Kubernetes. The optional [Flux synchronization resource](resources/flux_sync.md) uses its own explicit Kubernetes connection and can invoke a configured exec authentication plugin.

```hcl
provider "ocibundle" {
  registry = "registry.example.com"
  username = var.registry_username
  password = var.registry_password
  timeout  = "2m"
}
```

## Configuration

| Attribute | Required | Default | Description |
| --- | --- | --- | --- |
| `registry` | For `ocibundle_artifact` | — | Hostname with optional port. No scheme or repository path. |
| `username` | No | `OCIBUNDLE_USERNAME` | Literal registry username, including any `$` characters. |
| `password` | No | `OCIBUNDLE_PASSWORD` | Sensitive password/token. Supply together with username. |
| `plain_http` | No | `false` | Allow HTTP explicitly, including on loopback. Use only for trusted local registries. |
| `ca_certificate` | No | System trust | Additional PEM CA certificates, appended to system trust. |
| `kubernetes` | For `ocibundle_flux_sync` | — | Explicit HTTPS endpoint and optional CA plus token, client certificate/key or exec authentication. |
| `timeout` | No | `2m` | Positive Go duration per registry operation. |

Omitting both credentials enables anonymous access when the environment variables are also absent. Explicit empty strings suppress their environment fallback. An incomplete username/password pair is rejected. HTTPS certificate verification is always enabled; there is no skip-verification switch.

Registry access requires pull permissions for refresh and push permissions for publication. Explicit deletion also requires delete permissions. The provider does not create registry projects or repositories through a vendor-specific API.

The API is generic OCI Distribution. Actual authorization, immutability, retention and replication policies remain registry responsibilities.
