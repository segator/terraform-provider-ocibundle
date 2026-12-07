# Tasks

## 1. Release automation

- [x] 1.1 Configure release PRs, reusable verified publication and retry behavior; validate workflows with actionlint and configuration JSON parsing.
- [x] 1.2 Update distribution requirements and release documentation; validate all OpenSpec contracts.

## 2. Functional verification

- [x] 2.1 Run the existing Go checks, build and real registry integrations before pushing the automation.
- [ ] 2.2 Verify a real Release Please run creates the initial release PR and leaves publication untriggered.

## 3. First public release

- [x] 3.1 Add an exact-version public-registry installation check after publication; validate its workflow and isolated Terraform configuration.
- [ ] 3.2 Configure signing, merge the generated release PR and verify the automated upload includes all six ZIPs, manifest, checksums and a valid signature.
- [ ] 3.3 Register the provider in Terraform Registry and verify clean exact-version terraform init, validate and provider schema retrieval without a mirror.

## Workflow follow-up

- OpenTofu registry onboarding is separate from Terraform Registry publication.
