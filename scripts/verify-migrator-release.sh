#!/usr/bin/env bash
# Verifies fastly-tf-migrate release archives the way a user would consume
# them: checksum (and signature when present), unpack, version, and an offline
# migration of a golden fixture.
#
# Usage: scripts/verify-migrator-release.sh [--require-signature] <assets-dir> <version>
#   --require-signature  fail when SHA256SUMS.sig is missing (signed releases)
#   <assets-dir>         directory holding the release archives and SHA256SUMS
#   <version>            release version without the leading "v" (e.g. 0.4.0)
set -euo pipefail

require_signature=false
if [ "${1:-}" = "--require-signature" ]; then
  require_signature=true
  shift
fi

if [ "$#" -ne 2 ]; then
  echo "usage: $0 [--require-signature] <assets-dir> <version>" >&2
  exit 2
fi

assets_dir=$(cd "$1" && pwd)
version=$2
repo_root=$(cd "$(dirname "$0")/.." && pwd)
fixture="$repo_root/internal/migration/migrate/testdata/vcl"
platforms=(darwin_amd64 darwin_arm64 linux_amd64 linux_arm64 windows_amd64 windows_arm64)
sums="terraform-provider-fastly-beta_${version}_SHA256SUMS"

case "$(uname -s)_$(uname -m)" in
  Linux_x86_64) host=linux_amd64 ;;
  Linux_aarch64 | Linux_arm64) host=linux_arm64 ;;
  Darwin_x86_64) host=darwin_amd64 ;;
  Darwin_arm64) host=darwin_arm64 ;;
  *) echo "unsupported host $(uname -s)/$(uname -m)" >&2; exit 2 ;;
esac

if command -v sha256sum >/dev/null; then
  sha256=(sha256sum)
else
  sha256=(shasum -a 256)
fi

archive_name() {
  case "$1" in
    windows_*) echo "fastly-tf-migrate_${version}_$1.zip" ;;
    *) echo "fastly-tf-migrate_${version}_$1.tar.gz" ;;
  esac
}

cd "$assets_dir"

[ -f "$sums" ] || { echo "missing $sums" >&2; exit 1; }

if [ -f "$sums.sig" ]; then
  echo "==> Verifying signature of $sums"
  gpg --batch --verify "$sums.sig" "$sums"
elif [ "$require_signature" = true ]; then
  echo "missing $sums.sig" >&2
  exit 1
fi

echo "==> Verifying checksums"
for platform in "${platforms[@]}"; do
  archive=$(archive_name "$platform")
  [ -f "$archive" ] || { echo "missing $archive" >&2; exit 1; }
  line=$(grep -F "  $archive" "$sums") || { echo "$archive is not listed in $sums" >&2; exit 1; }
  echo "$line" | "${sha256[@]}" -c -
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "==> Unpacking $(archive_name "$host")"
mkdir "$work/bin"
tar -xzf "$(archive_name "$host")" -C "$work/bin"
migrator="$work/bin/fastly-tf-migrate"

echo "==> Checking version"
got=$("$migrator" version)
if [ "$got" != "v$version" ]; then
  echo "fastly-tf-migrate version printed '$got', want 'v$version'" >&2
  exit 1
fi
echo "$got"

echo "==> Running offline migration smoke test"
mkdir "$work/module"
cp "$fixture/before/"* "$work/module/"
# The migrator refuses to run without a lock file pinning a supported release
# of the provider being migrated from.
printf 'provider "registry.terraform.io/fastly/fastly" {\n  version = "9.1.0"\n}\n' > "$work/module/.terraform.lock.hcl"
(cd "$work/module" && "$migrator" migrate --write --backup-dir "$work/backups" </dev/null)
diff -r -x .terraform.lock.hcl "$fixture/after" "$work/module"

echo "==> fastly-tf-migrate $version release archives verified"
