# Compute ACL ownership experiment

Run `make test-migrator` for CLI unit tests and
`go test ./internal/resources/aclentries -count=1` for provider tests.
Run `make test-migration-acl-ownership-live` against an isolated Fastly account
with FASTLY_API_TOKEN and Compute ACL access. Use the repository Go toolchain,
Terraform 1.7 or newer, Bash, curl and jq.

The experimental command requires literal manage_entries = true and explicit
acceptance that future externally added prefixes will stay unmanaged. Its input
is an isolated two-resource fixture. The regular migrator keeps its collection
blockers until customer-project handoff and recovery are verified.

The harness creates an ACL using SDKv2 10.3.0, saves a clean legacy baseline
and adds an independent prefix. It previews scoped imports before a forget-only
state transition, rejects a mutating preview, verifies the saved import plan
again in the original backend and audits target API reads through apply and
the final no-op. It then reconciles drift and removes the managed collection,
checking that the independent prefix survives both operations. Cleanup deletes
the test ACL. Failed runs retain a private directory for recovery; if creation
failed before the ACL ID was recorded, inspect the legacy fixture state.
