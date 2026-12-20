#!/usr/bin/env bash
set -euo pipefail

archive="${1:?Usage: package-plus-release.sh OUTPUT.tar.gz (run from the repository root)}"
stage="$(mktemp -d)"
trap 'rm -rf -- "${stage}"' EXIT
package="${stage}/gotosocial"

mkdir -p "${package}/scripts" "${package}/example" "${package}/web" "$(dirname "${archive}")"
cp gotosocial LICENSE README.md CHANGELOG.md GOTOSOCIAL_PLUS.md \
  example/config.yaml example/gotosocial.service "${package}/"
cp scripts/social-federation-health "${package}/scripts/"
cp example/social-federation-health.service example/social-federation-health.timer \
  example/social-federation-monitoring.conf.example "${package}/example/"
# Keep the canonical paths expected by the default configuration. Retain the
# historical top-level copies for operators whose deployment scripts consume
# the older Plus archive layout.
cp -R web/assets web/template "${package}/web/"
cp -R web/assets web/template "${package}/"
tar -C "${stage}" -czf "${archive}" gotosocial
