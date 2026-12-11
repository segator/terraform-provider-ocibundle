# Design

## Context

The provider inspects the expected content tag before uploading. Harbor can return an exact missing-repository diagnostic there, including before the first repository is created.

## Goals / Non-Goals

- Recognize the missing repository when the diagnostic names the requested repository exactly.
- Preserve the existing failure handling for proxy, authentication, and unrelated repository errors.

## Decisions

Compare the NOT_FOUND message with the repository from the validated OCI reference. Exercise the response in the existing acceptance registry during its first manifest lookup.

## Risks / Trade-offs

The classification depends on Harbor's explicit error form. Other registry responses continue through the existing classification rules.
