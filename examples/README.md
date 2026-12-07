# Examples

These configurations illustrate the API. Before the first public release, install the locally built provider through the filesystem mirror described in [development](../docs/development.md).

- `provider/`: explicit registry configuration with environment credentials.
- `resources/ocibundle_artifact/`: `templatefile` rendering and a `radid_enabled` flag that removes an entire HelmRelease from the bundle. This is illustrative; the named charts/source must exist in the consumer's cluster.
- `flux/`: independently managed OCIRepository and root Kustomization consuming a digest-pinned bundle. Flux CRDs and the pull secret must already exist. Kubernetes provider access is required only by this example, never by the OCI publisher itself.

Removing an app from a bundle does not merely pause it: with Flux pruning enabled, its HelmRelease can be deleted and the corresponding chart uninstalled. Decide the product's deactivation/storage policy before using the flag against real workloads.
