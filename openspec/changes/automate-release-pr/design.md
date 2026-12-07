# Design

## Context

The existing tag workflow runs CI and GoReleaser, but there is no version proposal. GitHub does not trigger a second workflow for tags created by GITHUB_TOKEN.

## Goals / Non-Goals

Enable reviewed releases without a personal access token in CI. Complete the first signed release and registry onboarding, then verify an exact-version install from the public Terraform Registry. Provider runtime behavior remains unchanged.

## Decisions

- Use pinned Release Please with a Go strategy and initial version 0.1.0. Keep version state in its manifest.
- Create a draft release and force its tag to exist. Call the reusable publication workflow explicitly with that tag; do not rely on a tag event from GITHUB_TOKEN.
- Reuse the full CI workflow before GoReleaser publication. Upload signed assets to the draft, publishing only after upload completes.
- After publication, initialize and validate an exact-version consumer against the public Terraform Registry with an isolated direct-only CLI configuration. Retry boundedly for registry indexing; never fall back to a local mirror.
- Retain tag/manual retry entry points. Serialize publication by tag to avoid simultaneous uploads. Manual retries must target an existing version tag.

## Risks / Trade-offs

- Actions may be forbidden to create PRs: the repository must enable that permission.
- Bot-created PRs do not trigger normal pull_request CI: main CI runs before release preparation and the publication workflow verifies the exact release ref again.
- Missing GPG secrets leave a draft: configure the release key and retry the same tag; never overwrite a published version.

## Migration Plan

Land the automation, verify the generated release PR, provision the signing key and complete the authorized first publication. Register the provider in Terraform Registry once, then verify a clean public-registry install. Existing consumer resources and Terraform states are unaffected.
