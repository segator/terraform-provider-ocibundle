## MODIFIED Requirements

### Requirement: Safe explicit registry access
OCI publication SHALL use an explicit registry endpoint and either an explicit username/password pair or anonymous access. Registry operations SHALL NOT read Docker configuration, invoke credential helpers, or execute external programs. HTTPS SHALL validate certificates, with optional additional CA certificates. Plain HTTP SHALL require explicit opt-in. Kubernetes authentication is separate and may use an explicitly configured exec credential plugin.

#### Scenario: Literal robot username
- **WHEN** the username contains a dollar sign
- **THEN** the exact username SHALL be sent without shell expansion.

#### Scenario: Authentication or transport failure
- **WHEN** the registry returns an authentication error, a generic proxy 404, or a TLS/network error
- **THEN** the operation SHALL fail without reporting the artifact as absent or revealing credentials or file contents.
