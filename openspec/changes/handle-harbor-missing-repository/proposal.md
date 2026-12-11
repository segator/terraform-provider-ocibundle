# Proposal

## Why

Harbor can report the missing repository on the manifest lookup that precedes the first upload. The provider currently rejects that response and never attempts the first push.

## What Changes

- Recognize Harbor's exact missing-repository response for the requested repository.
- Exercise that first-publish path through the registry acceptance harness.

## Capabilities

### Modified Capabilities

- `artifact-lifecycle`: The first apply can publish an artifact in a repository that Harbor explicitly reports as absent.

## Impact

Registry response classification and the Terraform/OpenTofu registry integration scenario.
