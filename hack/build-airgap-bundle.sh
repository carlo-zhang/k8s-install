#!/usr/bin/env bash
set -Eeuo pipefail

# Build a Kubean-native air-gap resource bundle. The operating-system ISO is
# intentionally supplied later at installation time and imported with the
# official import_iso.sh helper.

KUBEAN_VERSION=${KUBEAN_VERSION:-v0.34.2}
K8S_VERSION=${K8S_VERSION:-v1.34.7}
OS_ID=${OS_ID:-ubuntu2404}
ARCH=${ARCH:-amd64}
OUTPUT_DIR=${OUTPUT_DIR:-"$PWD/output"}
USE_DAOCLOUD=${USE_DAOCLOUD:-true}
INSTALLER_BINARY=${INSTALLER_BINARY:-}
PLAN_ONLY=false

usage() {
  cat <<'EOF'
Usage:
  ./make-kubean-offline-bundle.sh [options]

Options:
  --kubean-version=v0.34.2
  --k8s-version=v1.34.7
  --os=ubuntu2404
  --arch=amd64
  --output-dir=/data/offline-output
  --use-daocloud=true|false
  --installer-binary=/path/to/k8s-install
  --plan-only                 Only validate and print the asset plan

Environment variables with the same names are also supported.
The default output is:
  kubean-v0.34.2-k8s-v1.34.7-ubuntu2404-amd64-airgap.tar
EOF
}

for arg in "$@"; do
  case "$arg" in
    --kubean-version=*) KUBEAN_VERSION=${arg#*=} ;;
    --k8s-version=*) K8S_VERSION=${arg#*=} ;;
    --os=*) OS_ID=${arg#*=} ;;
    --arch=*) ARCH=${arg#*=} ;;
    --output-dir=*) OUTPUT_DIR=${arg#*=} ;;
    --use-daocloud=*) USE_DAOCLOUD=${arg#*=} ;;
    --installer-binary=*) INSTALLER_BINARY=${arg#*=} ;;
    --plan-only) PLAN_ONLY=true ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown option: $arg" >&2; usage >&2; exit 2 ;;
  esac
done

KUBEAN_VERSION=${KUBEAN_VERSION#v}
K8S_VERSION=${K8S_VERSION#v}

die() { echo "[ERROR] $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"; }

for cmd in curl jq tar sha256sum; do need "$cmd"; done
case "$ARCH" in amd64|arm64) ;; *) die "supported arch: amd64 or arm64" ;; esac
case "$OS_ID" in
  ubuntu2004|ubuntu2204|ubuntu2404|kylin-v10sp3|rocky8|rocky9) ;;
  *) die "supported OS IDs: ubuntu2004, ubuntu2204, ubuntu2404, kylin-v10sp3, rocky8, rocky9" ;;
esac
case "$USE_DAOCLOUD" in true|false) ;; *) die "--use-daocloud must be true or false" ;; esac

TAG="v${KUBEAN_VERSION}"
K8S_TAG="v${K8S_VERSION}"
RELEASE_API="https://api.github.com/repos/kubean-io/kubean/releases/tags/${TAG}"
BUNDLE_NAME="kubean-${TAG}-k8s-${K8S_TAG}-${OS_ID}-${ARCH}-airgap"
WORK_DIR="$OUTPUT_DIR/$BUNDLE_NAME"
DOWNLOAD_DIR="$WORK_DIR/kubean-release"
BOOTSTRAP_DIR="$WORK_DIR/bootstrap-images"

mkdir -p "$OUTPUT_DIR"
META=$(mktemp)
trap 'rm -f "$META"' EXIT
CURL_API_ARGS=(-fsSL --retry 5 -H "Accept: application/vnd.github+json")
if [ -n "${GITHUB_TOKEN:-}" ]; then
  CURL_API_ARGS+=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
fi
curl "${CURL_API_ARGS[@]}" "$RELEASE_API" -o "$META"

jq -e --arg tag "$TAG" '.tag_name == $tag' "$META" >/dev/null || die "Kubean release not found: $TAG"
jq -r '.body' "$META" | grep -Fq "'${K8S_VERSION}'" || \
  die "Kubean $TAG support matrix does not list Kubernetes $K8S_VERSION"

ASSETS=(
  "files-${ARCH}-${TAG}.tar.gz"
  "files-${ARCH}.list"
  "images-${ARCH}-${TAG}.tar.gz"
  "images-${ARCH}.list"
  "os-pkgs-${OS_ID}-${TAG}.tar.gz"
  "import_iso.sh"
  "localartifactset.cr.yaml"
  "other_os_pkgs.sh"
  "sha256sum.txt"
)

for name in "${ASSETS[@]}"; do
  jq -e --arg name "$name" '.assets[] | select(.name == $name)' "$META" >/dev/null || \
    die "release $TAG does not contain required asset: $name"
done

echo "[PLAN] Kubean=$TAG Kubernetes=$K8S_TAG OS=$OS_ID ARCH=$ARCH"
jq -r --argjson names "$(printf '%s\n' "${ASSETS[@]}" | jq -R . | jq -s .)" \
  '.assets[] | select(.name as $n | $names | index($n)) | "  \(.name)\t\(.size) bytes"' "$META"

if $PLAN_ONLY; then
  echo "[OK] release, OS package and Kubernetes support matrix validated"
  exit 0
fi

need helm
if ! command -v skopeo >/dev/null 2>&1 && ! command -v docker >/dev/null 2>&1; then
  die "skopeo or docker is required to save the three Kubean bootstrap images"
fi

mkdir -p "$DOWNLOAD_DIR" "$BOOTSTRAP_DIR" "$WORK_DIR/chart" "$WORK_DIR/docs"

if [ -n "$INSTALLER_BINARY" ]; then
  [ -f "$INSTALLER_BINARY" ] || die "installer binary not found: $INSTALLER_BINARY"
  install -m 0755 "$INSTALLER_BINARY" "$WORK_DIR/k8s-install"
fi

asset_url() {
  local name=$1 url
  url=$(jq -r --arg name "$name" '.assets[] | select(.name == $name) | .browser_download_url' "$META")
  [ -n "$url" ] && [ "$url" != null ] || die "missing download URL for $name"
  if $USE_DAOCLOUD; then
    printf 'https://files.m.daocloud.io/%s\n' "${url#https://}"
  else
    printf '%s\n' "$url"
  fi
}

for name in "${ASSETS[@]}"; do
  url=$(asset_url "$name")
  echo "[DOWNLOAD] $name"
  curl -fL --retry 8 --retry-all-errors -C - "$url" -o "$DOWNLOAD_DIR/$name"
done

REQUIRED_SYSTEM_IMAGES=(
  "registry.k8s.io/metrics-server/metrics-server:v0.8.1"
  "docker.io/rancher/local-path-provisioner:v0.0.32"
  "registry.k8s.io/cpa/cluster-proportional-autoscaler:v1.8.8"
)
for image in "${REQUIRED_SYSTEM_IMAGES[@]}"; do
  grep -Fxq "$image" "$DOWNLOAD_DIR/images-${ARCH}.list" || \
    die "Kubean image list is missing required system image: $image"
done

for name in "${ASSETS[@]}"; do
  awk -v asset="$name" '$2 == asset || $2 == "*" asset { print }' \
    "$DOWNLOAD_DIR/sha256sum.txt"
done > "$WORK_DIR/OFFICIAL-ASSET-SHA256SUMS"
[ -s "$WORK_DIR/OFFICIAL-ASSET-SHA256SUMS" ] || die "official checksum file contains none of the selected assets"
(
  cd "$DOWNLOAD_DIR"
  while read -r sum name; do
    [ -z "${name:-}" ] || echo "$sum  $name" | sha256sum -c -
  done < "$WORK_DIR/OFFICIAL-ASSET-SHA256SUMS"
)

SOURCE_URL="https://github.com/kubean-io/kubean/archive/refs/tags/${TAG}.tar.gz"
$USE_DAOCLOUD && SOURCE_URL="https://files.m.daocloud.io/${SOURCE_URL#https://}"
echo "[DOWNLOAD] Kubean source for Helm chart"
curl -fL --retry 8 --retry-all-errors "$SOURCE_URL" -o "$WORK_DIR/kubean-source-${TAG}.tar.gz"
SOURCE_DIR=$(mktemp -d)
tar -xzf "$WORK_DIR/kubean-source-${TAG}.tar.gz" -C "$SOURCE_DIR" --strip-components=1
sed -i -E "s/^version:.*/version: \"${KUBEAN_VERSION}\"/" "$SOURCE_DIR/charts/kubean/Chart.yaml"
sed -i -E "s/^appVersion:.*/appVersion: \"${TAG}\"/" "$SOURCE_DIR/charts/kubean/Chart.yaml"
helm package "$SOURCE_DIR/charts/kubean" --destination "$WORK_DIR/chart"
rm -rf "$SOURCE_DIR"

save_image() {
  local original=$1
  local file=$2
  local source=$original
  $USE_DAOCLOUD && source="m.daocloud.io/$original"
  echo "[IMAGE] $original"
  if command -v skopeo >/dev/null 2>&1; then
    skopeo copy --retry-times 8 --override-os linux --override-arch "$ARCH" \
      "docker://$source" "docker-archive:$file:$original"
  else
    docker pull --platform "linux/$ARCH" "$source"
    docker tag "$source" "$original"
    docker save -o "$file" "$original"
  fi
}

save_image "ghcr.io/kubean-io/kubean-operator:${TAG}" "$BOOTSTRAP_DIR/kubean-operator-${TAG}-${ARCH}.tar"
save_image "ghcr.io/kubean-io/kubean-admission:${TAG}" "$BOOTSTRAP_DIR/kubean-admission-${TAG}-${ARCH}.tar"
save_image "ghcr.io/kubean-io/spray-job:${TAG}" "$BOOTSTRAP_DIR/spray-job-${TAG}-${ARCH}.tar"

cat > "$WORK_DIR/VERSIONS.env" <<EOF
KUBEAN_VERSION=$TAG
K8S_VERSION=$K8S_TAG
OS_ID=$OS_ID
ARCH=$ARCH
ISO_INCLUDED=false
EOF

cat > "$WORK_DIR/cluster-variables-example.yaml" <<EOF
# Pass these values to Kubean/Kubespray when creating the Cluster resources.
kube_version: $K8S_TAG
kube_network_plugin: calico
ntp_enabled: true
ntp_manage_config: true
ntp_servers:
  - "10.0.0.10 iburst"
kube_cert_validity_period: 876000h
kube_ca_cert_validity_period: 876000h
EOF

cat > "$WORK_DIR/docs/README.md" <<EOF
# $BUNDLE_NAME

This is a Kubean-native resource bundle for $OS_ID/$ARCH and Kubernetes $K8S_TAG.

## Contents

- Official Kubean $TAG files and image archives
- Official \\`os-pkgs-${OS_ID}-${TAG}.tar.gz\\`
- Kubean Helm chart packaged from the official $TAG source tag
- Kubean operator, admission and spray-job bootstrap images
- Official ISO import helper
- Checksums and example Kubernetes variables

## ISO workflow

The Ubuntu ISO is intentionally not included. At the installation site, provide an Ubuntu 24.04 AMD64 ISO and run the official \\`import_iso.sh\\` against the MinIO endpoint used by Kubean. Do not use an Ubuntu 22.04 ISO or OS package with this bundle.

## Validation

\\`\\`\\`bash
sha256sum -c SHA256SUMS
cat VERSIONS.env
\\`\\`\\`

The exact invocation of \\`import_iso.sh\\` depends on the MinIO address and credentials of the installer that consumes this resource bundle. Inspect its help/source before running it; the build script does not embed credentials.
EOF

(
  cd "$WORK_DIR"
  find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS
)

tar -cf "$OUTPUT_DIR/$BUNDLE_NAME.tar" -C "$OUTPUT_DIR" "$BUNDLE_NAME"
sha256sum "$OUTPUT_DIR/$BUNDLE_NAME.tar" > "$OUTPUT_DIR/$BUNDLE_NAME.tar.sha256"
echo "[DONE] $OUTPUT_DIR/$BUNDLE_NAME.tar"
cat "$OUTPUT_DIR/$BUNDLE_NAME.tar.sha256"
