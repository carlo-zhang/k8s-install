#!/usr/bin/env bash
set -Eeuo pipefail

KUBEAN_VERSION=${KUBEAN_VERSION:-v0.34.2}; K8S_VERSION=${K8S_VERSION:-v1.34.7}
OS_ID=${OS_ID:-ubuntu2404}; ARCH=${ARCH:-amd64}; OUTPUT_DIR=${OUTPUT_DIR:-"$PWD/output"}
USE_DAOCLOUD=${USE_DAOCLOUD:-true}; INSTALLER_BINARY=${INSTALLER_BINARY:-}; PLAN_ONLY=false; BUNDLE_TYPE=complete
usage() { echo 'Usage: build-airgap-bundle.sh --kubean-version=v0.34.2 --k8s-version=v1.34.7 --os=ubuntu2404 --arch=amd64 --output-dir=DIR [--bundle-type=complete|version] [--installer-binary=FILE] [--use-daocloud=true|false] [--plan-only]'; }
for arg in "$@"; do case "$arg" in
  --kubean-version=*) KUBEAN_VERSION=${arg#*=};; --k8s-version=*) K8S_VERSION=${arg#*=};;
  --os=*) OS_ID=${arg#*=};; --arch=*) ARCH=${arg#*=};; --output-dir=*) OUTPUT_DIR=${arg#*=};;
  --use-daocloud=*) USE_DAOCLOUD=${arg#*=};; --installer-binary=*) INSTALLER_BINARY=${arg#*=};;
  --bundle-type=*) BUNDLE_TYPE=${arg#*=};;
  --plan-only) PLAN_ONLY=true;; -h|--help) usage; exit 0;; *) echo "Unknown option: $arg" >&2; exit 2;; esac; done
case "$BUNDLE_TYPE" in complete|base|version);; *) echo "unsupported bundle type: $BUNDLE_TYPE" >&2; exit 2;; esac
KUBEAN_VERSION=${KUBEAN_VERSION#v}; K8S_VERSION=${K8S_VERSION#v}; TAG=v$KUBEAN_VERSION; K8S_TAG=v$K8S_VERSION
die() { echo "[ERROR] $*" >&2; exit 1; }; need() { command -v "$1" >/dev/null || die "missing command: $1"; }
for c in curl jq tar sha256sum; do need "$c"; done
case "$ARCH" in amd64|arm64);; *) die "unsupported arch: $ARCH";; esac
case "$OS_ID" in ubuntu2004|ubuntu2204|ubuntu2404|kylin-v10sp3|rocky8|rocky9);; *) die "unsupported OS: $OS_ID";; esac

API="https://api.github.com/repos/kubean-io/kubean/releases/tags/$TAG"; NAME="kubean-$TAG-k8s-$K8S_TAG-$OS_ID-$ARCH-airgap"
[[ $BUNDLE_TYPE != version ]] || NAME="${NAME%-airgap}-resources"
[[ $BUNDLE_TYPE != base ]] || NAME="k8s-install-base-kubean-$TAG-$ARCH"
ROOT="$OUTPUT_DIR/$NAME"; DL="$ROOT/.downloads"; META=$(mktemp); SRC=$(mktemp -d); trap 'rm -f "$META"; rm -rf "$SRC"' EXIT
mkdir -p "$OUTPUT_DIR"; args=(-fsSL --retry 5 -H 'Accept: application/vnd.github+json'); [ -z "${GITHUB_TOKEN:-}" ] || args+=(-H "Authorization: Bearer $GITHUB_TOKEN")
curl "${args[@]}" "$API" -o "$META"; jq -e --arg t "$TAG" '.tag_name==$t' "$META" >/dev/null || die "release not found: $TAG"
jq -r .body "$META" | grep -Fq "'$K8S_VERSION'" || die "$TAG does not support Kubernetes $K8S_VERSION"
ASSETS=("files-$ARCH-$TAG.tar.gz" "files-$ARCH.list" "images-$ARCH.list" "os-pkgs-$OS_ID-$TAG.tar.gz" import_iso.sh localartifactset.cr.yaml sha256sum.txt)
if [[ $BUNDLE_TYPE == base ]]; then ASSETS=(); fi
for n in "${ASSETS[@]}"; do jq -e --arg n "$n" '.assets[]|select(.name==$n)' "$META" >/dev/null || die "missing asset: $n"; done
echo "[PLAN] Kubean=$TAG Kubernetes=$K8S_TAG OS=$OS_ID ARCH=$ARCH"; printf '  %s\n' "${ASSETS[@]}"; $PLAN_ONLY && exit 0
need skopeo
if [[ $BUNDLE_TYPE != version ]]; then
  need helm; need docker
  [ -s "$INSTALLER_BINARY" ] || die "installer binary not found: $INSTALLER_BINARY"
fi
mkdir -p "$DL" "$ROOT"/{kind,kubean,kubespray-binary,kubespray-image,metadata,oci,os-pkgs,registry,tools,docs}
asset_url() { local u; u=$(jq -r --arg n "$1" '.assets[]|select(.name==$n)|.browser_download_url' "$META"); $USE_DAOCLOUD && echo "https://files.m.daocloud.io/${u#https://}" || echo "$u"; }
mirror_url() { $USE_DAOCLOUD && echo "https://files.m.daocloud.io/${1#https://}" || echo "$1"; }
download() { [ -s "$2" ] && return; echo "[DOWNLOAD] $(basename "$2")"; curl -fL --retry 8 --retry-all-errors "$1" -o "$2"; }
for n in "${ASSETS[@]}"; do download "$(asset_url "$n")" "$DL/$n"; done
if [[ $BUNDLE_TYPE != base ]]; then
for n in "${ASSETS[@]}"; do awk -v a="$n" '$2==a || $2=="*"a {print}' "$DL/sha256sum.txt"; done > "$ROOT/OFFICIAL-ASSET-SHA256SUMS"
os_asset="os-pkgs-$OS_ID-$TAG.tar.gz"
os_digest=$(awk -v a="$os_asset" '$2==a || $2=="*"a {print $1}' "$ROOT/OFFICIAL-ASSET-SHA256SUMS")
[[ $os_digest =~ ^[0-9a-f]{64}$ ]] || die "missing or ambiguous official checksum for $os_asset"
while read -r sum file; do [ -z "${file:-}" ] || (cd "$DL" && echo "$sum  $file" | sha256sum -c -); done < "$ROOT/OFFICIAL-ASSET-SHA256SUMS"

cp "$DL/files-$ARCH-$TAG.tar.gz" "$ROOT/kubespray-binary/offline-files.tar.gz"
cp "$DL/localartifactset.cr.yaml" "$ROOT/kubespray-binary/"; cp "$DL/os-pkgs-$OS_ID-$TAG.tar.gz" "$ROOT/os-pkgs/"; cp "$DL/images-$ARCH.list" "$ROOT/metadata/"
cp "$DL/import_iso.sh" "$ROOT/os-pkgs/import_iso.sh"; chmod 0755 "$ROOT/os-pkgs/import_iso.sh"
fi
source_url=$(mirror_url "https://github.com/kubean-io/kubean/archive/refs/tags/$TAG.tar.gz"); download "$source_url" "$DL/source.tar.gz"
tar -xzf "$DL/source.tar.gz" -C "$SRC" --strip-components=1
if [[ $BUNDLE_TYPE != base ]]; then
cp "$SRC/artifacts/import_files.sh" "$ROOT/kubespray-binary/"

FALLBACK=(quay.io/calico/node:v3.30.7 quay.io/calico/cni:v3.30.7 quay.io/calico/kube-controllers:v3.30.7 quay.io/calico/typha:v3.30.7)
FALLBACK+=(docker.io/library/busybox:1.34.1)
if [[ $BUNDLE_TYPE == complete ]]; then
  FALLBACK+=(ghcr.io/carlo-zhang/kubemananger:0.0.7)
fi
printf '%s\n' "${FALLBACK[@]}" >> "$ROOT/metadata/images-$ARCH.list"; awk 'NF&&!x[$0]++' "$ROOT/metadata/images-$ARCH.list" > "$ROOT/metadata/i"; mv "$ROOT/metadata/i" "$ROOT/metadata/images-$ARCH.list"
REQUIRED_PATTERNS=('^registry.k8s.io/metrics-server/metrics-server:' '^docker.io/rancher/local-path-provisioner:' '^registry.k8s.io/cpa/cluster-proportional-autoscaler:')
for pattern in "${REQUIRED_PATTERNS[@]}"; do grep -Eq "$pattern" "$ROOT/metadata/images-$ARCH.list" || die "missing required image pattern: $pattern"; done
sed 's/^/- /' "$ROOT/metadata/images-$ARCH.list" > "$ROOT/kubespray-image/images.list"
fi
copy_image() {
  local image=$1 destination=$2
  if $USE_DAOCLOUD; then
    skopeo copy --retry-times 4 --override-os linux --override-arch "$ARCH" \
      "docker://m.daocloud.io/$image" "$destination" && return 0
    echo "[WARN] DaoCloud has no usable $image; retrying the upstream registry" >&2
  fi
  skopeo copy --retry-times 8 --override-os linux --override-arch "$ARCH" \
    "docker://$image" "$destination"
}
build_minio_archive() {
  local image=$1 output=$2 component tag binary asset repo context
  component=${image#quay.io/minio/}; component=${component%%:*}; tag=${image##*:}
  case "$component" in minio) repo=minio/minio; binary=minio;; mc) repo=minio/mc; binary=mc;; *) return 1;; esac
  asset="$binary.linux-$ARCH.$tag"; context=$(mktemp -d)
  echo "[BUILD] $image from the official GitHub release binary"
  download "$(mirror_url "https://github.com/$repo/releases/download/$tag/$asset")" "$context/$binary"
  download "$(mirror_url "https://github.com/$repo/releases/download/$tag/$asset.sha256sum")" "$context/$asset.sha256sum"
  (cd "$context" && echo "$(awk 'NR==1 {print $1}' "$asset.sha256sum")  $binary" | sha256sum -c -)
  chmod 0755 "$context/$binary"
  if ! docker image inspect alpine:3.16 >/dev/null 2>&1; then
    copy_image docker.io/library/alpine:3.16 docker-daemon:alpine:3.16
  fi
  cat > "$context/Dockerfile" <<EOF
FROM alpine:3.16
RUN apk add --no-cache ca-certificates
COPY $binary /usr/bin/$binary
ENTRYPOINT ["/usr/bin/$binary"]
EOF
  docker build --platform "linux/$ARCH" -t "$image" "$context"
  docker save -o "$output" "$image"
  rm -rf "$context"
}
archive() {
  echo "[BOOTSTRAP] $1"
  case "$1" in quay.io/minio/minio:*|quay.io/minio/mc:*) build_minio_archive "$1" "$2";; *) copy_image "$1" "docker-archive:$2:$1";; esac
}
oci() { echo "[TARGET] $1"; copy_image "$1" "oci:$ROOT/oci:$1"; }
if [[ $BUNDLE_TYPE == base ]]; then
  oci ghcr.io/carlo-zhang/kubemananger:0.0.7
else
  while read -r i; do [ -z "$i" ] || oci "$i"; done < "$ROOT/metadata/images-$ARCH.list"
fi
if [[ $BUNDLE_TYPE == version ]]; then
  printf 'kind: kubernetes-resources\nkubeanVersion: %s\nkubernetesVersion: %s\nos: %s\narch: %s\n' "$TAG" "$K8S_TAG" "$OS_ID" "$ARCH" > "$ROOT/.meta"
  (cd "$ROOT" && find . -type f ! -path './.downloads/*' ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
  tar --exclude="$NAME/.downloads" -cf "$OUTPUT_DIR/$NAME.tar" -C "$OUTPUT_DIR" "$NAME"
  (cd "$OUTPUT_DIR" && sha256sum "$NAME.tar" > "$NAME.tar.sha256")
  exit 0
fi
install -m0755 "$INSTALLER_BINARY" "$ROOT/k8s-install"
sed -i -E "s/^version:.*/version: \"$KUBEAN_VERSION\"/;s/^appVersion:.*/appVersion: \"$TAG\"/" "$SRC/charts/kubean/Chart.yaml"
helm package "$SRC/charts/kubean" --destination "$ROOT/kubean"
mkdir -p "$ROOT/kubemanager"
download https://github.com/carlo-zhang/kubemananger/releases/download/v0.0.7/kubemanager-0.0.7.tgz "$ROOT/kubemanager/kubemanager-0.0.7.tgz"
(cd "$ROOT/kubemanager" && printf '%s\n' '72fbc1a464857413dc6d1d43f68fb9feb114d887eb6eef77c1f2fbe6cddd55d0  kubemanager-0.0.7.tgz' | sha256sum -c -)
install -m0755 hack/install-kubemanager.sh "$ROOT/kubemanager/install.sh"
archive docker.io/kindest/node:v1.32.2 "$ROOT/kind/kind-node-v1.32.2.tar"
BOOT=("ghcr.io/kubean-io/kubean-admission:$TAG" "ghcr.io/kubean-io/kubean-operator:$TAG" "ghcr.io/kubean-io/spray-job:$TAG" 'quay.io/minio/mc:RELEASE.2022-07-29T19-17-16Z' 'quay.io/minio/minio:RELEASE.2022-07-29T19-40-48Z' 'docker.io/library/registry:2.8.1' 'ghcr.io/helm/chartmuseum:v0.16.6')
printf '%s\n' docker.io/kindest/node:v1.32.2 "${BOOT[@]}" > "$ROOT/metadata/bootstrap-images.list"
for i in "${BOOT[@]}"; do f=$(echo "$i"|tr '/:' '__').tar; case "$i" in ghcr.io/kubean-io/*) d=kubean;; *) d=registry;; esac; archive "$i" "$ROOT/$d/$f"; done

echo '[CHART] downloading bootstrap charts'
helm pull minio --repo https://charts.min.io/ --version 4.0.8 --destination "$ROOT/registry"
helm pull docker-registry --repo https://twuni.github.io/docker-registry.helm --version 2.2.2 --destination "$ROOT/registry"
helm pull chartmuseum --repo https://chartmuseum.github.io/charts --version 3.10.5 --destination "$ROOT/registry"
download "$(mirror_url "https://github.com/kubernetes-sigs/kind/releases/download/v0.27.0/kind-linux-$ARCH")" "$ROOT/tools/kind"
download "$(mirror_url "https://dl.k8s.io/release/$K8S_TAG/bin/linux/$ARCH/kubectl")" "$ROOT/tools/kubectl"
download "$(mirror_url "https://github.com/mikefarah/yq/releases/download/v4.45.4/yq_linux_$ARCH")" "$ROOT/tools/yq"
download "$(mirror_url "https://github.com/lework/skopeo-binary/releases/download/v1.18.0/skopeo-linux-$ARCH")" "$ROOT/tools/skopeo"
download "$(mirror_url "https://get.helm.sh/helm-v3.17.3-linux-$ARCH.tar.gz")" "$DL/helm.tar.gz"; tar -xzf "$DL/helm.tar.gz" -C "$SRC"; cp "$SRC/linux-$ARCH/helm" "$ROOT/kind/helm"
download "https://dl.min.io/client/mc/release/linux-$ARCH/archive/mc.RELEASE.2025-04-16T18-13-26Z" "$ROOT/tools/mc"
syncer_arch=$ARCH
[[ $ARCH != amd64 ]] || syncer_arch=x86_64
syncer_asset="charts-syncer_0.0.23_linux_$syncer_arch.tar.gz"
download "$(mirror_url "https://github.com/DaoCloud/charts-syncer/releases/download/v0.0.23/$syncer_asset")" "$DL/$syncer_asset"
tar -xOzf "$DL/$syncer_asset" charts-syncer > "$ROOT/tools/charts-syncer"
chmod 0755 "$ROOT/tools/"* "$ROOT/kind/helm"
case "$ARCH" in
  amd64) podman_digest=3c6f75a3dbbba9126ce98012b0b33b5b0d3c4509c9c44ae7c9ec9a3da2ecd433 ;;
  arm64) podman_digest=0e49584e0275f854d5dcbc60f836b23e626fee279ce2dc545f76c9abd26fd5d0 ;;
esac
podman_asset="podman-linux-$ARCH.tar.gz"
[[ $podman_digest =~ ^[0-9a-f]{64}$ ]] || die "invalid pinned Podman checksum for $ARCH"
download "$(mirror_url "https://github.com/mgoltzsche/podman-static/releases/download/v5.4.2/$podman_asset")" "$ROOT/tools/$podman_asset"
(cd "$ROOT/tools" && printf '%s  %s\n' "$podman_digest" "$podman_asset" | sha256sum -c -)
install -m0755 hack/install-offline-podman.sh "$ROOT/tools/install-offline-podman.sh"

cp sample/clusterConfig.yaml "$ROOT/clusterConfig.yaml"
sed -i -E "s#fullPackagePath: .*#fullPackagePath: /root/$NAME#;s#isoPath: .*#isoPath: /root/system.iso#;s#osPackagePath: .*#osPackagePath: /root/$NAME/os-pkgs/os-pkgs-$OS_ID-$TAG.tar.gz#;s#kubeanVersion: .*#kubeanVersion: $TAG#;s#k8sVersion: .*#k8sVersion: $K8S_TAG#" "$ROOT/clusterConfig.yaml"
cat > "$ROOT/.meta" <<EOF
arch: $ARCH
bundleType: $BUNDLE_TYPE
mode: k8s-only
iso: supplied-by-user
kubeanVersion: $TAG
kubernetesVersion: $K8S_TAG
os: $OS_ID
EOF
cat > "$ROOT/install.sh" <<'EOF'
#!/usr/bin/env bash
set -Eeuo pipefail
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd); CONFIG=${CONFIG:-$ROOT/clusterConfig.yaml}; ISO=; CHECK=false; ARGS=()
for a in "$@"; do case "$a" in --iso=*) ISO=${a#*=};; --check-only) CHECK=true;; -j*|--steps=*) ARGS+=("$a");; *) echo "未知参数: $a" >&2; exit 2;; esac; done
[ "$(id -u)" -eq 0 ] || { echo '请使用 root 执行' >&2; exit 1; }
(cd "$ROOT" && sha256sum -c SHA256SUMS)
BASE=false
if grep -qx 'bundleType: base' "$ROOT/.meta"; then
  BASE=true
  [[ -z $ISO && ${#ARGS[@]} == 0 ]] || { echo '基础包不接受 ISO 或步骤参数，请在启动后单独导入' >&2; exit 1; }
else
  [ -s "$ISO" ] || { echo '请指定 --iso=/绝对路径/系统.iso' >&2; exit 1; }
fi
$CHECK && { echo '离线资源校验通过'; exit 0; }
if ! $CHECK; then
  if [[ ${KIND_EXPERIMENTAL_PROVIDER:-} == podman ]] || ! docker info >/dev/null 2>&1; then
    "$ROOT/tools/install-offline-podman.sh"
    export PATH="/usr/local/bin:$PATH"
    export KIND_EXPERIMENTAL_PROVIDER=podman
  fi
fi
for f in k8s-install tools/kind tools/kubectl tools/yq tools/skopeo kind/helm oci/index.json; do [ -s "$ROOT/$f" ] || { echo "缺少 $f" >&2; exit 1; }; done
install -d /opt/k8s-install/bin; for f in k8s-install tools/kind tools/kubectl tools/yq tools/skopeo tools/mc tools/charts-syncer kind/helm; do install -m0755 "$ROOT/$f" "/opt/k8s-install/bin/$(basename "$f")"; done; export PATH=/opt/k8s-install/bin:$PATH
if $BASE; then
  base_config=$(mktemp)
  trap 'rm -f -- "$base_config"' EXIT
  ROOT_PATH="$ROOT" yq '.spec.fullPackagePath = strenv(ROOT_PATH) | .spec.osRepos.type = "none" | del(.spec.osRepos.isoPath, .spec.osRepos.osPackagePath)' "$CONFIG" > "$base_config"
  k8s-install cluster-create -c "$base_config" --use-original-repo=false -j1,2,4
  exit 0
fi
OSPKG=$(find "$ROOT/os-pkgs" -maxdepth 1 -name 'os-pkgs-*.tar.gz' -print -quit); [ -s "$OSPKG" ] || { echo '缺少 OS 软件包' >&2; exit 1; }
yq -i ".spec.fullPackagePath=\"$ROOT\" | .spec.osRepos.isoPath=\"$ISO\" | .spec.osRepos.osPackagePath=\"$OSPKG\"" "$CONFIG"
$CHECK && { echo '离线资源与配置检查通过'; exit 0; }
k8s-install cluster-create -c "$CONFIG" --use-original-repo=false "${ARGS[@]}"
if (( ${#ARGS[@]} == 0 )); then
  "$ROOT/kubemanager/install.sh" "$CONFIG"
fi
EOF
chmod 0755 "$ROOT/install.sh"
cat > "$ROOT/README.md" <<EOF
# k8s-install 完整离线包

- OS: $OS_ID/$ARCH；Kubernetes: $K8S_TAG；Kubean: $TAG
- 包含 Kind、MinIO、Registry、ChartMuseum、metrics-server、local-path-provisioner、DNS autoscaler和目标集群镜像。
- Calico 同时提供 v3.31.5 与兼容旧 CPU 的 v3.30.7，可在 clusterConfig.yaml 中选择。
- Kubemanager v0.0.7 随包提供；完整安装成功后部署到首个控制节点，指定步骤时可单独运行 kubemanager/install.sh。

修改 clusterConfig.yaml 的节点、密码、NTP 后执行：

    sudo ./install.sh --iso=/root/系统镜像.iso --check-only
    sudo ./install.sh --iso=/root/系统镜像.iso
EOF
if [[ $BUNDLE_TYPE == base ]]; then
  cat > "$ROOT/README.md" <<'EOF'
# k8s-install 基础离线包

修改 clusterConfig.yaml 后执行 sudo ./install.sh。此步骤只启动引导集群、
MinIO、Registry、Kubean 并导入 Kubemanager 镜像，不安装目标 Kubernetes。

随后用 /opt/k8s-install/bin/k8s-install import-artifact 按需导入独立版本包、
系统 ISO 和 OS 补充包。针对目标集群完成部署后，运行 kubemanager/install.sh。
EOF
fi
cp "$ROOT/README.md" "$ROOT/docs/INSTALL.md"
(cd "$ROOT" && find . -type f ! -path './.downloads/*' ! -name SHA256SUMS ! -name clusterConfig.yaml -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
rm -rf "$DL"; tar -cf "$OUTPUT_DIR/$NAME.tar" -C "$OUTPUT_DIR" "$NAME"; sha256sum "$OUTPUT_DIR/$NAME.tar" > "$OUTPUT_DIR/$NAME.tar.sha256"
echo "[DONE] $OUTPUT_DIR/$NAME.tar"
