#!/bin/bash

function misc::timing::start() { SECONDS=0; }
function misc::timing::elapse() { echo "[INFO]: time elapsed: $SECONDS (s)"; }

function misc::is_on_upgrade() {
  [ "$IsOnUpgrade" = "true" ]
}

function misc::exec_with_retry() {
  if [ $# -eq 0 ]; then
    echo "[Error] no command specified" >&2
    exit 2
  fi
  for i in {1..3}; do
    if "$@"; then
      return 0
    fi
    echo "[Warning] command failed; retry $i/3: $*" >&2
    sleep 2
  done
  echo "[Error] command failed: $*" >&2
  exit 2
}

function misc::check_chart_tgz_file() {
  local pattern=$1
  local version=$2
  if ! ls $pattern 2>/dev/null | grep -q "$version"; then
    echo "[Error] chart version $version was not found: $pattern" >&2
    exit 1
  fi
}

function misc::send_ISO_to_minio() {
  local minio_url=$1 minio_user=$2 minio_pass=$3 iso_path=$4
  if [ -z "$iso_path" ]; then return 0; fi
  [ -f "$iso_path" ] || { echo "[Error] ISO not found: $iso_path" >&2; exit 1; }
  (
    set -e
    local work digest prefix objects
    work=$(mktemp -d)
    trap 'if mountpoint -q "$work/iso"; then umount "$work/iso" || exit 1; fi; rm -rf -- "$work/mc"; rm -f -- "$work/complete"; rmdir -- "$work/iso" "$work" 2>/dev/null || true' EXIT
    mkdir "$work/iso"
    export MC_CONFIG_DIR="$work/mc"
    exec 9>/var/lock/kubean-import.lock
    flock -x 9
    iso::add_mc_host_conf "$minio_url" "$minio_user" "$minio_pass"
    iso::ensure_kubean_bucket
    mount -o loop,ro "$iso_path" "$work/iso"
    prefix=$(iso::mk_server_path "$work/iso")
    [[ "$prefix" == /* && "$prefix" != / ]] || { echo '[Error] Unknown ISO repository layout' >&2; exit 1; }
    prefix="kubeaniominioserver/kubean$prefix"
    digest=$(sha256sum -- "$iso_path")
    digest=${digest%% *}
    objects=$(mc ls --json "$prefix/")
    if [[ -n "$objects" ]]; then
      if [[ $(mc cat "$prefix/.k8s-install-iso-sha256" 2>/dev/null) == "$digest" ]]; then
        echo "ISO already imported: $iso_path"
        exit 0
      fi
      echo "[Error] ISO repository already exists at $prefix; refusing to overwrite it" >&2
      exit 1
    fi
    iso::import_data "$iso_path" "$work/iso" false "$minio_url"
    printf '%s\n' "$digest" > "$work/complete"
    mc cp --quiet "$work/complete" "$prefix/.k8s-install-iso-sha256"
  )
}

function misc::send_kubespray_binary_to_minio() {
  local minio_url=$1 offline_folder=$2 minio_user=$3 minio_pass=$4
  if [ -z "$offline_folder" ] && [ "$InstallationMode" = "import-artifact" ]; then return 0; fi
  export MINIO_USER="$minio_user" MINIO_PASS="$minio_pass"
  pushd "$offline_folder/kubespray-binary" >/dev/null
  # Kubean v0.34.2 packages still use the removed mc config host
  # syntax. Convert the extracted helper for current MinIO clients.
  sed -i \
    -e 's/mc config host add/mc alias set/g' \
    -e 's/mc config host remove/mc alias remove/g' \
    import_files.sh
  bash import_files.sh "$minio_url"
  popd >/dev/null
}

function misc::send_os_pkgs_to_minio() {
  local minio_url=$1 minio_user=$2 minio_pass=$3 os_pkg_path=$4
  if [ -z "$os_pkg_path" ] && [ "$InstallationMode" = "import-artifact" ]; then return 0; fi
  [ -f "$os_pkg_path" ] || return 0
  export MINIO_USER="$minio_user" MINIO_PASS="$minio_pass"
  local dest_path
  dest_path=$(mktemp -d)
  tar -xf "$os_pkg_path" --strip-components 1 -C "$dest_path"
  pushd "$dest_path" >/dev/null
  sed -i \
    -e 's/mc config host add/mc alias set/g' \
    -e 's/mc config host remove/mc alias remove/g' \
    import_ospkgs.sh
  for package in os-pkgs-amd64.tar.gz os-pkgs-arm64.tar.gz; do
    [ ! -f "$package" ] || bash import_ospkgs.sh "$minio_url" "$package"
  done
  popd >/dev/null
  rm -rf "$dest_path"
}
