# Proposal

## Why

The provider has signed tag-based publishing but no automation that proposes a version. Contributors need a reviewable release PR before the first public version.

## What Changes

- Generate and maintain a release PR from conventional commits on main.
- After that PR is merged, create a draft release and explicitly invoke verified, signed publication in the same workflow chain.
- Keep manual tag/retry publication available; document signing and registry prerequisites.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `provider-distribution`: reviewed release preparation and complete signed publication.

## Impact

GitHub Actions, Release Please configuration, release documentation and OpenSpec. Provider behavior and consumer configuration are unchanged.
