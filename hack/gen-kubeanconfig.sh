#!/bin/bash

scripts_home=pkg/scripts
kubean_config="$scripts_home/kubeanConfig.yaml"
playbooks_paths=$(find "$scripts_home/kubean/playbooks" -type f -name 'k8spb1_*')
clusterops_files=$(find "$scripts_home/kubean/clusterops" -type f)
kubean_other_files=$(find "$scripts_home/kubean" -type f -not -regex '.*/playbooks/.*' -not -regex '.*/clusterops/.*')

configmap_list=()
cm_store_path=$(mktemp -d)

clean_up() {
  rm -rf "$cm_store_path"
}

configmap_exist() {
  local configmap=$1
  for cm in "${configmap_list[@]}"; do
    [ "$configmap" == "$cm" ] && return 
  done
  return 1
}

trap clean_up EXIT

> "$kubean_config"

function process_yaml_file() {
  local f=$1
  local config_file=$2
  local extra_substitution_expr=
  [[ "$(cat "$f")" =~ ^--- ]] || extra_substitution_expr+='-e 1s/^/---\n/ '
  [[ "$(cat -e "$f")" =~ .*\$$ ]] || extra_substitution_expr+='-e $a\ '
  sed -e 's/[[:blank:]]*$//g' $extra_substitution_expr "$f" >> "$config_file"
}

for f in $kubean_other_files; do
  process_yaml_file "$f" "$kubean_config"
done

for f in $clusterops_files; do
  process_yaml_file "$f" "$kubean_config"
done

for playbook_path in $playbooks_paths; do
  f=$(basename "$playbook_path")
  configmap_name=$(awk -F_ '{print $1}' <<<"$f")
  if ! configmap_exist "$configmap_name"; then
    configmap_list+=("$configmap_name")
    cat >> "$cm_store_path/$configmap_name.yml" <<EOF
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: $configmap_name
  namespace: kubean-system
  labels:
    kubean.io/actionSource: configmap
data: null
EOF
  fi
  playbook_name=$(awk -F_ '{print $2}' <<<"$f")
  eval yq -i \".data.\\\"$playbook_name\\\" \|\= load_str\(\\\"<(sed 's/[[:blank:]]*$//g' "$playbook_path")\\\"\)\" "$cm_store_path/$configmap_name.yml"
done

for cm in ${configmap_list[@]}; do
  sed -r 's/\{\{.*}}/{{ "&" }}/g' "$cm_store_path/$cm.yml" >> $kubean_config
done
