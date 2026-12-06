#!/bin/env bash
set -e
export PATH="/usr/local/bin:$PATH"

log_debug() { echo $@; }
log_info() { echo -e "\033[1;32m$@\033[0m"; }
log_error() { echo -e "\033[1;31m$@\033[0m"; exit 1; }

cluster_name=$(kind get clusters)
# ==============================================
[ -z "$cluster_name" ] && log_error "No kind cluster found"
container_name=$cluster_name-control-plane

# ==============================================
if [ -x "$(command -v docker)" ] && docker ps | grep -q $container_name; then
    local_cri=docker
fi
if [ -x "$(command -v podman)" ] && podman ps | grep -q $container_name; then
    local_cri=podman
fi
[ -z "$local_cri" ] && log_error "No container runtime found or container $container_name is not running"
log_info "Use $local_cri"

# ==============================================
log_info "Check expiration before renewal"
$local_cri exec $container_name kubeadm certs check-expiration

# ==============================================
log_info "Update certificates for $cluster_name"
$local_cri exec $container_name kubeadm certs renew all

# ==============================================
log_info "Restart containers of control-plane"
$local_cri exec $container_name bash -c 'crictl ps | grep -E "\skube-(apiserver|scheduler|controller-manager)|etcd\s" | awk "{print \$1}" | xargs crictl rm -f >/dev/null'

# ==============================================
log_info "Wait for control-plane to be ready"
loop_count=0
until $local_cri exec $container_name kubectl cluster-info &>/dev/null; do
  [ $loop_count -gt 300 ] && log_error "Timeout, control-plane is not ready"
  sleep 1
  ((++loop_count))
done

# ==============================================
log_info "Fetch and update kubeconfig"

log_debug "Backup /var/lib/k8s-install/kind-$cluster_name.kube-conf"
cp /var/lib/k8s-install/kind-$cluster_name.kube-conf{,.bak}

log_debug "Update /var/lib/k8s-install/kind-$cluster_name.kube-conf"
kind get kubeconfig --name $cluster_name > /var/lib/k8s-install/kind-$cluster_name.kube-conf
chmod 600 /var/lib/k8s-install/kind-$cluster_name.kube-conf
sed -i 's#://:\([0-9]\+\)#://0.0.0.0:\1#g' /var/lib/k8s-install/kind-$cluster_name.kube-conf
kubectl --kubeconfig /var/lib/k8s-install/kind-$cluster_name.kube-conf cluster-info >/dev/null

log_debug "Backup ~/.kube/config"
cp ~/.kube/config{,.bak}

log_debug "Update ~/.kube/config"
export KUBECONFIG=~/.kube/config
kubectl config set users.kind-$cluster_name.client-certificate-data "$(yq '.users[0].user.client-certificate-data' /var/lib/k8s-install/kind-$cluster_name.kube-conf)"
kubectl config set users.kind-$cluster_name.client-key-data "$(yq '.users[0].user.client-key-data' /var/lib/k8s-install/kind-$cluster_name.kube-conf)"
kubectl --context kind-$cluster_name cluster-info >/dev/null

# ==============================================
log_info "Check expiration after renewal"
$local_cri exec $container_name kubeadm certs check-expiration
