# Tasks

## 1. Release automation

- [x] 1.1 Configure release PRs, reusable verified publication and retry behavior; validate workflows with actionlint and configuration JSON parsing.
- [x] 1.2 Update distribution requirements and release documentation; validate all OpenSpec contracts.

## 2. Functional verification

- [x] 2.1 Run the existing Go checks, build and real registry integrations before pushing the automation.
- [ ] 2.2 Verify a real Release Please run creates the initial release PR and leaves publication untriggered.

## Workflow follow-up

- Merge the first release PR only after consumer validation and signing-key setup.
- Register the published provider separately with the registries.
