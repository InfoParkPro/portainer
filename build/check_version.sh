#!/usr/bin/env bash
#
# Checks that every place the fork version is recorded agrees with
# portainer.APIVersion in api/portainer.go. The deploy build runs this so a
# partial version bump (for example only package.json and APIVersion) fails
# before the image is built.
#
# Usage: build/check_version.sh   (from any directory)
set -euo pipefail

cd "$(dirname "$0")/.."

if ! command -v jq >/dev/null 2>&1; then
  echo "check_version.sh: jq is required" >&2
  exit 2
fi

fixture=api/datastore/test_data/output_24_to_latest.json

expected=$(sed -nE 's/^[[:space:]]*APIVersion = "([^"]+)".*/\1/p' api/portainer.go)
if [ -z "$expected" ]; then
  echo "check_version.sh: unable to read APIVersion from api/portainer.go" >&2
  exit 2
fi

status=0
check() {
  local label=$1 actual=$2
  if [ "$actual" = "$expected" ]; then
    printf '  ok    %-44s %s\n' "$label" "$actual"
  else
    printf '  FAIL  %-44s %s (expected %s)\n' "$label" "${actual:-<missing>}" "$expected"
    status=1
  fi
}

check "api/portainer.go APIVersion"          "$expected"
check "package.json version"                 "$(jq -r .version package.json)"
check "api/http/handler/handler.go @version" "$(sed -nE 's|^// @version +||p' api/http/handler/handler.go 2>/dev/null)"
check "api/docs/openapi.yaml info.version"   "$(sed -nE 's|^  version: +||p' api/docs/openapi.yaml 2>/dev/null)"
check "api/docs/swagger.yaml info.version"   "$(sed -nE 's|^  version: +||p' api/docs/swagger.yaml 2>/dev/null)"
check "test_data VERSION.SchemaVersion"      "$(jq -r '.version.VERSION | fromjson | .SchemaVersion' "$fixture")"
check "test_data KubectlShellImage tag"      "$(jq -r '.settings.KubectlShellImage | split(":")[1]' "$fixture")"

if [ $status -ne 0 ]; then
  cat >&2 <<EOF

Fork version metadata is out of sync with APIVersion = $expected.

Fix all locations in one "chore(deploy): bump version to <version>" commit on
the deploy branch. If handler.go @version changed, regenerate the API docs
with "make docs-build docs-validate" and commit them in the same commit.
EOF
fi

exit $status
