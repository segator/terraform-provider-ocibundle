# Design

## Context

The existing tag workflow runs CI and GoReleaser, but there is no version proposal. GitHub does not trigger a second workflow for tags created by GITHUB_TOKEN.

## Goals / Non-Goals

Enable reviewed releases without a personal access token. Do not publish the first release, register it in a provider registry, or change provider runtime behavior during setup.

## Decisions

- Use pinned Release Please with a Go strategy and initial version 0.1.0. Keep version state in its manifest.
- Create a draft release and force its tag to exist. Call the reusable publication workflow explicitly with that tag; do not rely on a tag event from GITHUB_TOKEN.
- Reuse the full CI workflow before GoReleaser publication. Upload signed assets to the draft, publishing only after upload completes.
- Retain tag/manual retry entry points. Serialize publication by tag to avoid simultaneous uploads. Manual retries must target an existing version tag.

## Risks / Trade-offs

- Actions may be forbidden to create PRs: the repository must enable that permission.
- Bot-created PRs do not trigger normal pull_request CI: main CI runs before release preparation and the publication workflow verifies the exact release ref again.
- Missing GPG secrets leave a draft: configure the release key and retry the same tag; never overwrite a published version.

## Migration Plan

Land the automation, verify the generated release PR and leave it open pending consumer rehearsal. Existing artifacts and Terraform states are unaffected.
