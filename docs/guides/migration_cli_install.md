---
page_title: Installing fastly-tf-migrate
subcategory: "Guides"
---

## Installing fastly-tf-migrate

`fastly-tf-migrate` rewrites Terraform configuration written for the
`fastly/fastly` provider so it uses this provider's resources. It works
offline: it reads `.tf` files and `.terraform.lock.hcl`, never Terraform state
or the Fastly API.

### Choosing a version

Every provider release on
[GitHub](https://github.com/fastly/terraform-provider-fastly-beta/releases)
also contains `fastly-tf-migrate` archives built from the same commit. Use the
`fastly-tf-migrate` release whose version matches the provider version you
are migrating to. `fastly-tf-migrate version` prints that version.

### Downloading

Download the archive for your platform, plus the `SHA256SUMS` file and its
`.sig` signature, from the release:

| Platform              | Archive                                    |
|-----------------------|--------------------------------------------|
| macOS (Apple silicon) | `fastly-tf-migrate_<VERSION>_darwin_arm64.tar.gz` |
| macOS (Intel)         | `fastly-tf-migrate_<VERSION>_darwin_amd64.tar.gz` |
| Linux (x86-64)        | `fastly-tf-migrate_<VERSION>_linux_amd64.tar.gz`  |
| Linux (ARM64)         | `fastly-tf-migrate_<VERSION>_linux_arm64.tar.gz`  |
| Windows (x86-64)      | `fastly-tf-migrate_<VERSION>_windows_amd64.zip`   |
| Windows (ARM64)       | `fastly-tf-migrate_<VERSION>_windows_arm64.zip`   |

`<VERSION>` is the release version without the leading `v`, for example
`0.4.0` for the `v0.4.0` release.

### Verifying

The checksum file is the one Terraform uses to verify the provider, and it is
signed with the same key the Terraform Registry lists for this provider.
Import that key from the Registry once, then verify the signature and the
archive's checksum. This needs `curl`, `jq` and `gpg`.

```shell
VERSION=0.4.0
ARCHIVE=fastly-tf-migrate_${VERSION}_linux_amd64.tar.gz
SUMS=terraform-provider-fastly-beta_${VERSION}_SHA256SUMS

curl -fsSL "https://registry.terraform.io/v1/providers/fastly/fastly-beta/${VERSION}/download/linux/amd64" |
  jq -r '.signing_keys.gpg_public_keys[].ascii_armor' | gpg --import

gpg --verify "${SUMS}.sig" "${SUMS}"
grep -F "  ${ARCHIVE}" "${SUMS}" | sha256sum -c -
```

On macOS, use `shasum -a 256 -c -` instead of `sha256sum -c -`.

### Installing

Unpack the archive and put `fastly-tf-migrate` (`fastly-tf-migrate.exe` on
Windows) in a directory on your `PATH`:

```shell
tar -xzf "${ARCHIVE}" fastly-tf-migrate
install -m 0755 fastly-tf-migrate /usr/local/bin/fastly-tf-migrate
fastly-tf-migrate version
```

### Running

From the root module you want to migrate:

```shell
fastly-tf-migrate analyze            # report what can and cannot be migrated
fastly-tf-migrate migrate --dry-run  # preview the HCL changes
fastly-tf-migrate migrate --write    # apply them, keeping private backups
```

`fastly-tf-migrate migrate --write` never changes Terraform state or Fastly.
Review the result with `terraform plan` before applying. See
[HCL Syntax Changes](hcl_syntax_changes.md) for how configuration differs between
the two providers.
