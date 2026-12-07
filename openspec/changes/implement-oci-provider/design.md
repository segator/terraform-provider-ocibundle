# Design

## Context

The repository starts with an Apache-2.0 license and no code. Consumers need rendered-file plan diffs and content-addressed artifacts usable by Flux. The provider will publish artifacts; Kubernetes resources, rendering and cloud secret lookup remain in the caller.

## Goals / Non-Goals

Goals: a standalone protocol-6 provider, explicit authentication, deterministic bundle identity, safe refresh and retention, import, and functional verification with both Terraform and OpenTofu.

Non-goals: building Helm charts, rendering templates, managing Kubernetes objects or their health, discovering cloud credentials, configuring registry replication, releasing a public version or registering the provider during implementation.

## Decisions

- Use Terraform Plugin Framework with `ocibundle_artifact`. Keep rendered files as a map in state for useful plan diffs; provider credentials do not belong in resource attributes.
- Configure one explicit registry per provider instance. Aliases support multiple registries. No ambient Docker login or credential helpers. Optional environment variables supply explicitly documented credentials.
- Use go-containerregistry for the OCI transport and Go's tar implementation for the bundle. This is a smaller dependency boundary than importing the Flux CLI or cloud authentication packages. Preserve Flux config/content media types.
- Hash canonical JSON `{files, annotations}` so metadata changes also select a new immutable tag. Record a versioned format annotation and deterministic metadata. Compute the tag during planning when all inputs are known; compute the actual manifest digest when publishing or reading.
- Store the full tag reference as the resource ID. Read checks remote content; missing objects leave state and are recreated by Terraform. Import reconstructs input files and annotations from the bundle with bounds and path validation. Unexpected manifests fail closed.
- Retain artifacts on delete by default, including all historical content on update. An explicit opt-in deletes the current digest only after verifying it; OCI deletion can remove other tags pointing to that digest.
- Keep resource ownership independent of registry replication or Flux readiness. This provider's successful apply means the origin registry accepted and returned the expected manifest, not that any cluster consumed it.
- Verify lifecycle behavior with a temporary authenticated OCI registry and real CLI processes. No unit-test suite. Keep integration infrastructure local and credentials synthetic.

## Risks / Trade-offs

- Files remain in state/plans; sensitive marking is redaction, not encryption. A 32 MiB inline limit and 10,000-file limit bound memory use and imports.
- A registry cannot universally provide atomic create-if-absent tags; concurrent writers need external coordination or registry immutability. Recheck writes and never deliberately overwrite a known collision.
- Formatting or compression changes could change manifest digests, so format versioning and stable outputs matter.
- Read relies on available registry credentials; saved plans and disabled refresh cannot detect subsequent deletion.
- Import accepts artifacts produced by this format, not arbitrary OCI images or every historical Flux archive.
- OpenSpec 2.3.0 pulls a vulnerable transitive tar version; override tar to patched 8.1.4 and validate the CLI with that version.
