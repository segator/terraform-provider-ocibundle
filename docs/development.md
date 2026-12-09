# Development

The runtime provider is a standalone Go binary. Development uses Go 1.27.4, Node 26.12.1 for OpenSpec, and Docker/Flux plus a Terraform or OpenTofu CLI for integration. Tool versions for Go and Node are in `.mise.toml`.

## Build and local installation

```sh
mise install
npm ci --ignore-scripts
make build
```

Before registry publication, initialize using a **filesystem mirror**. Copy the executable to:

```text
<mirror>/registry.terraform.io/segator/ocibundle/0.0.1/<os>_<arch>/terraform-provider-ocibundle_v0.0.1
```

For OpenTofu's short source address, use `registry.opentofu.org` in the same layout. For Windows, append `.exe` to the binary. Put this in a temporary CLI configuration and select it through `TF_CLI_CONFIG_FILE`:

```hcl
provider_installation {
  filesystem_mirror {
    path    = "/absolute/path/to/mirror"
    include = ["registry.terraform.io/segator/ocibundle", "registry.opentofu.org/segator/ocibundle"]
  }
  direct {
    exclude = ["registry.terraform.io/segator/ocibundle", "registry.opentofu.org/segator/ocibundle"]
  }
}
```

Use `source = "segator/ocibundle"`, `version = "0.0.1"` in local configuration. This mirror version is only a development fixture, not a released version. The integration runner configures an isolated mirror automatically and never changes the user's Terraform CLI configuration.

## Checks

```sh
make check
make spec-check
make integration TF_CLI=tofu
make integration TF_CLI=terraform
make integration-flux TF_CLI=tofu
make integration-flux TF_CLI=terraform
make release-check
```

`make integration` starts a disposable `registry:3.0.0` container bound to loopback, fronts it with a TLS/authentication proxy, and runs real CLI operations. It covers:

- Create/no-op and changed-file plan diffs.
- Deterministic identity, metadata updates and reuse of identical artifacts.
- Import, missing-artifact recovery and immutable-tag collision failure.
- Authentication failure, generic proxy 404 and TLS/explicit HTTP behavior.
- Default retention, explicit digest deletion and preservation of historical updates.
- Unknown file values resolved at apply and payloads larger than typical shell environment limits.
- Invalid paths and file/directory conflicts.
- Actual Flux extraction, with no kubeconfig or Docker credentials.

The runner uses only synthetic credentials. Normal exits clean up the temporary working directory and container. A forcibly killed runner may leave its test container; inspect `docker ps` and remove that container manually. No unit suite is included in this initial version.

## OpenSpec

Functional contracts are under `openspec/specs/`. The initial proposal, design, delta specifications and task checklist are in `openspec/changes/implement-oci-provider/`.

```sh
npx openspec list --specs
npx openspec validate --all --strict --no-interactive
```

Use OpenSpec changes for subsequent behavioral changes and update the integration scenarios with the contract. OpenSpec is a development dependency, never a provider runtime dependency. The npm lockfile overrides the transitive `tar` dependency to patched `8.1.4`.

The Flux suite additionally needs kind, kubectl and Flux on PATH. It creates a
new kind cluster from a saved plan with unknown connection inputs, installs the
two Flux controllers, and cleans up its own cluster and registry. Production
resource code does not execute those bootstrap commands. See
[flux_sync](resources/flux_sync.md) for the lifecycle and drift contract.
