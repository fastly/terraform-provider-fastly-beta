# Compute service migration end-to-end test

Exercises `fastly-tf-migrate` and the provider's `MoveState` against a live
legacy `fastly_service_compute` (package, domain, backend, and a `resource_link`
to a `fastly_compute_acl`).

## Flow

1. The migrator refuses `activate = false` and writes nothing.
2. Apply a legacy `fastly_service_compute` with the published legacy provider,
   then `apply -refresh-only` (persists schema v0 state).
3. `fastly-tf-migrate analyze`, `migrate --dry-run`, `migrate --write`.
4. Switch to the locally built provider (via `dev_overrides` for `fastly/fastly`)
   and plan: no create or delete (so no replace), the service and ACL record
   their previous addresses, the ACL is a no-op, and the `resource_link` is
   unchanged.
5. Apply, then require a no-op `plan -detailed-exitcode`.
6. The service and ACL IDs must be unchanged, and the active version must still
   link the original ACL under the original link ID.
7. Only the new address remains in state with the lifecycle settings preserved,
   and re-running the migrator proposes no further changes.
8. Destroy. On failure an emergency destroy, a name-prefix API sweep and an ACL
   delete run.

## Running

```bash
export FASTLY_API_TOKEN=...
make test-migration-compute

# Or directly:
./scripts/test-migration-compute/run.sh
```

Requires `terraform`, `go`, `jq` and `curl`. Set `LEGACY_PROVIDER_VERSION` to change the
legacy provider version (default `9.5.0`) and `KEEP_WORK_DIR=1` to keep the
work directory.
