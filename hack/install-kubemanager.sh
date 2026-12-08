#!/usr/bin/env bash
set -Eeuo pipefail

# The v0.0.1 chart does not expose Deployment tolerations as Helm values.
if [[ ${1:-} == --post-render ]]; then
  exec yq eval '(select(.kind == "Deployment") | .spec.template.spec.tolerations) += [
    {"key":"node-role.kubernetes.io/control-plane","operator":"Exists","effect":"NoSchedule"},
    {"key":"node-role.kubernetes.io/master","operator":"Exists","effect":"NoSchedule"}
  ]' -
fi

config=${1:?clusterConfig.yaml required}
chart_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
kubeconfig=${KUBEMANAGER_KUBECONFIG:-/etc/kubernetes/admin.conf}
k() { kubectl --kubeconfig "$kubeconfig" "$@"; }
node=$(yq -r '.spec.masterNodes[0].nodeName // ""' "$config")
[[ -n $node && -s $kubeconfig ]] ||
  { echo 'Kubemanager requires a control-plane node and target kubeconfig' >&2; exit 1; }
k get --raw=/readyz >/dev/null
while IFS= read -r expected_node; do
  [[ -z $expected_node ]] || k wait --for=condition=Ready "node/$expected_node" --timeout=120s
done < <(yq -r '.spec.workerNodes[] | .nodeName' "$config")
k wait --for=condition=Ready "node/$node" --timeout=120s
if [[ $(k get "node/$node" -o json | yq -r '.metadata.labels | has("node-role.kubernetes.io/control-plane")') != true ]]; then
  echo "Kubemanager target $node is not a control-plane node" >&2
  exit 1
fi
hostname_label=$(k get "node/$node" -o json | yq -r '.metadata.labels."kubernetes.io/hostname" // ""')
[[ -n $hostname_label ]]
provisioner=$(k -n local-path-storage get deployment local-path-provisioner \
  -o jsonpath='{.spec.template.spec.containers[0].image}')
case "$provisioner" in
  */docker.io/rancher/local-path-provisioner:*) registry=${provisioner%/docker.io/rancher/local-path-provisioner:*};;
  *) echo "Cannot identify offline registry from local-path-provisioner: $provisioner" >&2; exit 1;;
esac

state=/var/lib/k8s-install/kubemanager
umask 077
install -d -m0700 "$state"
server=$(k config view --minify -o jsonpath='{.clusters[0].cluster.server}')
state_id=$(printf '%s' "$server" | sha256sum | cut -d' ' -f1)
values="$state/$state_id.yaml"
if [[ ! -s $values ]]; then
  password=$(openssl rand -hex 18)
  key=$(openssl rand -hex 32)
  (set -o noclobber; printf 'auth:\n  adminPassword: "%s"\n  credentialKey: "%s"\n' "$password" "$key" > "$values")
fi
helm --kubeconfig "$kubeconfig" upgrade --install kubemanager "$chart_dir/kubemanager-0.0.1.tgz" \
  --namespace kubemanager-system --create-namespace --wait --timeout 5m \
  --values "$values" --set database.enabled=false --set replicaCount=1 \
  --set-string "storage.hostPath.nodeSelector.kubernetes\\.io/hostname=$hostname_label" \
  --set-string "image.repository=$registry/ghcr.io/carlo-zhang/kubemananger" \
  --post-renderer "$chart_dir/install.sh" --post-renderer-args=--post-render
printf 'Kubemanager ready on %s; initial credentials: %s\n' "$node" "$values"
