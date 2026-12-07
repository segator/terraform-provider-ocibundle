# OCI publication

## Purpose

Publish rendered text files as deterministic OCI artifacts that Flux can consume, without shell tools or organization-specific infrastructure dependencies.

## ADDED Requirements

### Requirement: Deterministic bundle identity
The provider SHALL build a reproducible gzip tar layer with Flux media types. The tag SHALL be `sha256-` followed by the SHA-256 of canonical JSON containing files and user annotations. File ordering, timestamps, username, timezone, and platform SHALL NOT alter the artifact digest. Reserved format, revision, and creation annotations SHALL be provider-owned.

#### Scenario: Equivalent input
- **WHEN** the same file map and annotations are supplied in a different order
- **THEN** the tag and manifest digest SHALL remain identical and an existing identical artifact SHALL be reused.

#### Scenario: Content or metadata changes
- **WHEN** a file or user annotation changes
- **THEN** the desired tag SHALL change and the previous artifact SHALL remain available.

### Requirement: Safe explicit registry access
The provider SHALL use an explicit registry endpoint and either an explicit username/password pair or anonymous access. It SHALL NOT read Docker configuration, invoke credential helpers, or execute external programs. HTTPS SHALL validate certificates, with optional additional CA certificates. Plain HTTP SHALL require explicit opt-in.

#### Scenario: Literal robot username
- **WHEN** the username contains a dollar sign
- **THEN** the exact username SHALL be sent without shell expansion.

#### Scenario: Authentication or transport failure
- **WHEN** the registry returns an authentication error, a generic proxy 404, or a TLS/network error
- **THEN** the operation SHALL fail without reporting the artifact as absent or revealing credentials or file contents.

### Requirement: Bound and validate input
The provider SHALL reject absolute paths, traversal, backslashes, empty or noncanonical paths, overlapping file/directory paths, invalid UTF-8, and reserved annotations. It SHALL limit inline file content to 32 MiB and 10,000 files, and annotation data to 64 KiB. It SHALL package regular text files only.

#### Scenario: Malformed bundle
- **WHEN** input includes `../escape.yaml` or a path that is both a file and a parent directory
- **THEN** validation SHALL reject the bundle before a registry write.
