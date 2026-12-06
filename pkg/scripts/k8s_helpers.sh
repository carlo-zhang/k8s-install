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
  export MINIO_USER="$minio_user" MINIO_PASS="$minio_pass"
  iso::import_main "$minio_url" "$iso_path"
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
