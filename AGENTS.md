# Repository instructions

- Use the personal GitHub SSH identity `segator`; do not use `roche-shell` here.
- Functional contracts live in `openspec/specs/`; changes are described in `openspec/changes/`.
- Keep provider behavior generic. Do not copy private infrastructure configuration or credentials here.
- Use Go libraries for OCI operations, never shell out from the provider.
- No unit tests for now; exercise the real provider against a local registry with Terraform and OpenTofu.
- Run `make check`, `make integration`, and `npm run spec:check` before publishing changes.
- Release Please proposes versions; merging a release PR publishes signed binaries only after verification and signing setup. Registry registration is separate.
