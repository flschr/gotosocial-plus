#!/usr/bin/env bash
set -euo pipefail

archive="${1:?Usage: verify-plus-release.sh ARCHIVE.tar.gz [EXPECTED_VERSION]}"
expected_version="${2:-}"
stage="$(mktemp -d)"
trap 'rm -rf -- "${stage}"' EXIT

tar -xzf "${archive}" -C "${stage}"
package="${stage}/gotosocial"

for path in \
  gotosocial \
  CHANGELOG.md \
  web/assets/dist/base.css \
  web/assets/dist/settings.js \
  web/template \
  assets/dist/base.css \
  assets/dist/settings.js \
  template
do
  test -e "${package}/${path}"
done

diff -qr "${package}/assets" "${package}/web/assets"
diff -qr "${package}/template" "${package}/web/template"

if [[ -n "${expected_version}" ]]
then
  version_output="$("${package}/gotosocial" --version)"
  grep -Fq "${expected_version}" <<<"${version_output}"
fi
