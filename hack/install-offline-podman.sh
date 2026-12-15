#!/usr/bin/env bash
set -Eeuo pipefail
die() { echo "[Podman] $*" >&2; exit 1; }
case "$(uname -m)" in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
  *) die "不支持的架构：$(uname -m)" ;;
esac
archive="$(dirname "$0")/podman-linux-$arch.tar.gz"
minimum=5.4.2
if command -v podman >/dev/null; then
  current=$(podman --version | awk '{print $3}')
  [[ $current =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "无法识别现有 Podman 版本：$current"
  if [[ $(printf '%s\n' "$minimum" "$current" | sort -V | head -n1) == "$minimum" ]]; then
    podman info >/dev/null || die '现有 Podman 版本满足要求，但运行时检查失败'
    exit 0
  fi
fi

[[ -s $archive ]] || die "缺少 $archive"
tar -tzf "$archive" >/dev/null || die 'Podman 离线归档不可读'
if command -v podman >/dev/null; then
  containers=$(podman ps -aq) || die '无法检查旧 Podman 的容器，停止替换'
  [[ -z $containers ]] || die '旧 Podman 已有容器，停止替换；不会删除数据'
  if command -v rpm >/dev/null && rpm -q podman >/dev/null 2>&1; then
    rpm -e --test podman || die '卸载旧 Podman 会破坏 RPM 依赖'
    rpm -e podman
  elif command -v dpkg >/dev/null && [[ $(dpkg-query -W -f='${Status}' podman 2>/dev/null || true) == 'install ok installed' ]]; then
    dpkg --no-act --remove podman || die '卸载旧 Podman 会破坏 DEB 依赖'
    dpkg --remove podman
  elif [[ $(command -v podman) != /usr/local/bin/podman ]]; then
    die '无法识别旧 Podman 的安装来源，请先手动处理'
  fi
fi
tar -xzf "$archive" --strip-components=1 -C / --no-same-owner --exclude=README.md
/usr/local/bin/podman info >/dev/null || die '离线安装后运行时检查失败，请检查 OCI runtime 与 cgroup'
/usr/local/bin/podman --version
