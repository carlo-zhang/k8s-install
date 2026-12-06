#!/usr/bin/env bash
set -Eeuo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
BINARY=${1:-"$ROOT/dist/k8s-install"}
TMP_CONFIG=$(mktemp)
rm -f "$TMP_CONFIG"
trap 'rm -f "$TMP_CONFIG"' EXIT

[ -x "$BINARY" ] || { echo "missing executable: $BINARY" >&2; exit 1; }
"$BINARY" version | grep -q '[[:alnum:]]'
"$BINARY" --help | grep -q 'cluster-create'
"$BINARY" --help | grep -q 'generate-config'
"$BINARY" --help | grep -q 'import-artifact'
if "$BINARY" cluster-create --help | grep -q -- '--manifest'; then
  echo "manifest flag must not be exposed" >&2
  exit 1
fi
"$BINARY" generate-config --master=1 --worker=1 --output="$TMP_CONFIG"
grep -q 'kubeanVersion: v0.34.2' "$TMP_CONFIG"
grep -q 'k8sVersion: v1.34.7' "$TMP_CONFIG"
grep -q 'metrics_server_enabled: true' "$TMP_CONFIG"
grep -q 'kube_ca_cert_validity_period: 876000h' "$TMP_CONFIG"
grep -q 'calico_version: v3.30.7' "$TMP_CONFIG"

# Prevent removed product tests and release automation from returning.
forbidden='amamba|ghippo|insight|ipavo|kpanda|kcollie|mcamel|mspider|skoala|externalMiddlewares|db_comp_map|BuiltinDB|ExternalRedis|gitlab\.daocloud\.cn/ndx/engineering/infrastructure/dce5-installer'
if grep -RIE --exclude=smoke.sh "$forbidden" \
  "$ROOT/test" "$ROOT/hack" "$ROOT/.github" "$ROOT/pkg" "$ROOT/sample" 2>/dev/null; then
  echo "legacy product namespace or release target found" >&2
  exit 1
fi

bash -n "$ROOT/hack/build-airgap-bundle.sh"
jq -e '.include | length > 0' "$ROOT/profiles/bundles.json" >/dev/null
echo "k8s-install smoke test passed"
