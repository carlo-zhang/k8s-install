#!/bin/bash


ARCH=${ARCH:-"$(arch)"}

function kind::require_arch() {
  case $ARCH in
  "amd64" | "x86_64" | "")
    echo "amd64"
    ;;
  "aarch64"| "arm64")
    echo "arm64"
    ;;
  esac
}


###########################
# new a config file contains those variables
##########################
function kind::new(){
  local kindName=$1
  local kindCfgFile=$2
  local kindKubeConfigPath=$3
  local kubeanVersion=$4
  local OfflineFolder=${5-""}
  local localCRI=${6:-"podman"}
  local RegistryMode=${7:-"${MODE_OFFICIAL_SERVICE}"}
  local Registry=${8-""}
  local RegistryUser=${9-""}
  local RegistryPwd=${10-""}
  local ChartMuseum_User=${11:-"rootuser"}
  local ChartMuseum_Pass=${12:-"rootpass123"}
  local ChartMuseum_Repo=${13:-"http://127.0.0.1:8081"}
  local BinaryMode=${14:-"${MODE_OFFICIAL_SERVICE}"}
  local OSRepoMode=${15:-"${MODE_OFFICIAL_SERVICE}"}
  local BinaryRepositoryURI=${16:-"http://127.0.0.1:9000"}
  local ChartRepoMode=${17:-"${MODE_OFFICIAL_SERVICE}"}
  local MINIO_USER="rootuser"
  local MINIO_PASS="rootpass123"
  if [ -x "$(command -v docker)" ]; then
        ## use docker first
        localCRI=docker
  elif [ -x "$(command -v podman)" ]; then
        localCRI=podman
  fi
  if [ "${BinaryMode}" == "${MODE_BUILTIN}" ] || [ "${BinaryMode}" == "${MODE_EXTERNAL}" ]; then
    BinaryRepositoryURI=${BinaryRepositoryURI/kubean/}
  fi
  local kind_internal_variable_file=$(mktemp -p "${TMP_ROOT}")
  echo "kindName=$kindName"           > $kind_internal_variable_file
  echo "kindCfgFile=$kindCfgFile"     >> $kind_internal_variable_file
  echo "kubeanVersion=$kubeanVersion" >> $kind_internal_variable_file
  echo "OfflineFolder=$OfflineFolder" >> $kind_internal_variable_file
  echo "localCRI=$localCRI"           >> $kind_internal_variable_file
  echo "kindKubeConfigPath=$kindKubeConfigPath" >> $kind_internal_variable_file
  echo "RegistryMode=$RegistryMode"   >> $kind_internal_variable_file
  echo "Registry=$Registry"           >> $kind_internal_variable_file
  echo "ExtRegistryUser=$RegistryUser"   >> $kind_internal_variable_file
  echo "ExtRegistryPwd=$RegistryPwd"     >> $kind_internal_variable_file
  echo "MINIO_USER=$MINIO_USER" >> $kind_internal_variable_file
  echo "MINIO_PASS=$MINIO_PASS" >> $kind_internal_variable_file
  echo "ChartMuseum_User=$ChartMuseum_User" >> $kind_internal_variable_file
  echo "ChartMuseum_Pass=$ChartMuseum_Pass" >> $kind_internal_variable_file
  echo "ChartMuseum_Repo=$ChartMuseum_Repo" >> $kind_internal_variable_file
  echo "BinaryMode=${BinaryMode}"     >> $kind_internal_variable_file
  echo "OSRepoMode=${OSRepoMode}"     >> $kind_internal_variable_file
  echo "BinaryRepositoryURI=${BinaryRepositoryURI}"   >> $kind_internal_variable_file
  echo "export kindRun=\"\$localCRI exec -i --privileged \${kindName}-control-plane bash -c\"" >> $kind_internal_variable_file
  echo "$kind_internal_variable_file" # print Stdout as return value
}
###########################################333

#########################
function kind::disable_firewall() {
  if systemctl is-active --quiet firewalld; then
    echo "Disabling firewall"
    systemctl disable --now firewalld
  elif systemctl is-active --quiet ufw; then
    echo "Disabling ufw"
    systemctl disable --now ufw
  fi
}

function kind::clean_kind() {
  local kindName=$1
  local service_file=$2

  echo "Clean tinder cluster if exists..."
  if [ -f "$service_file" ]; then
    echo "Found existing systemd service: ${service_file}"

    # Stop and disable the service
    if systemctl is-enabled ${service_file} &>/dev/null; then
      echo "Disabling existing systemd service..."
      systemctl disable ${service_file} || true
    fi
    
    if systemctl is-active ${service_file} &>/dev/null; then
      echo "Stopping existing systemd service..."
      systemctl stop ${service_file} || true
    fi
    
    # Delete the service file
    echo "Removing existing systemd service file..."
    rm -f "$service_file"

    systemctl daemon-reload
    
    echo "Successfully cleaned up previous systemd service."
  fi

  # Stop the systemd wrapper before deleting the container. Otherwise a
  # restart-enabled Podman unit can recreate or restart the Kind node while
  # kind is trying to remove it.
  kind delete cluster --name="${kindName}"
}

function kind::launch_kind() {
  varFile=$1
  source $varFile

  kind::disable_firewall

  if misc::is_on_upgrade ; then
    ## not empty "upgradeSequence"
    ## try to fetch kubeconfig from  existing kind_cluster and over-write kind_k8s_kubeconfig to kindKubeConfigPath.
    echo "==========Checking kind Cluster when perform Upgrade action. "
    local existing_kind_kubeconfig=$( kind get kubeconfig --name=${kindName} || echo "not found kind cluster" )
    if ! echo $existing_kind_kubeconfig | grep "apiVersion" >/dev/null 2>&1; then
      echo "can not fetch kubeconfig from kind k8s when perform Upgrade action."
      exit 1
    fi
    echo "$existing_kind_kubeconfig" > $kindKubeConfigPath
    sed -i 's#://:#://0.0.0.0:#' $kindKubeConfigPath
    kubectl cluster-info --context kind-${kindName} --kubeconfig $kindKubeConfigPath
    kind::inject_update_cert_cron
    kubean::create_update_kubeconf_task "$ClusterName"
    echo "==========Kind Cluster has been already when perform Upgrade action. "
    return
  fi

  local kind_version=$(kind version | awk '{print $2}')
  local kind_node_version=${KIND_NODE_VERMAP[$kind_version]}

  if "$TINDER_KIND_INITED"; then
    yq -i '.networking.disableDefaultCNI = true' "$KindConfig"
  fi

  #"加载boostrap所需的离线kind镜像...."
  echo "Loading kind images which required in bootstrapper."
  if [ "$OfflineFolder" != "" ]; then
    $localCRI load -i $(common::find_newer_file "${OfflineFolder}/kind" "kind-node-${kind_node_version}.tar")
    echo "Loading Done"
  fi
  misc::timing::elapse
  local service_file="/etc/systemd/system/container-${kindName}-control-plane.service"
  kind::clean_kind "${kindName}" "${service_file}"
  echo "Launch Tinder Cluster(powered by kind)..🔥 "
  # 在临时VM里，启动kind集群
  export kindRun="$localCRI exec -i --privileged ${kindName}-control-plane bash -c "
  if [ ! -f "$KindConfig" ];then
    echo "[Error] Failed to find Kind config: $KindConfig"
    exit 1
  fi
  if [ "$localCRI" == "podman" ]; then
    export KIND_EXPERIMENTAL_PROVIDER=podman
    echo "Output \"export KIND_EXPERIMENTAL_PROVIDER=podman\" to $HOME/.${SHELL##*/}rc"
    grep -q "^export KIND_EXPERIMENTAL_PROVIDER" "$HOME/.${SHELL##*/}rc" || echo -e "\nexport KIND_EXPERIMENTAL_PROVIDER=podman\n" >> "$HOME/.${SHELL##*/}rc"
  fi
  local kind_image_repo="docker.io"
  kind::ensure_ipv6_enabled
  mkdir -p "${TinderResourcesMountPath}/etcd" "${TinderResourcesMountPath}/cni"
  kind create cluster --name "${kindName}" --image "$kind_image_repo/kindest/node:${kind_node_version}" --config "$KindConfig" --kubeconfig "$kindKubeConfigPath"
  sed -i 's#://:#://0.0.0.0:#' $kindKubeConfigPath
  kubectl cluster-info --context kind-${kindName} --kubeconfig $kindKubeConfigPath
  echo "==========Kind Cluster is ready. 3.2.1..launch! 🚀 "

  # Workaround for issue:https://github.com/kubernetes-sigs/kind/issues/3071
  # Ensure kind works after podman restart container
  ${kindRun} "sed -i 's/server: .*:6443/server: https:\/\/127.0.0.1:6443/g' /etc/kubernetes/controller-manager.conf "
  ${kindRun} "sed -i 's/server: .*:6443/server: https:\/\/127.0.0.1:6443/g' /etc/kubernetes/scheduler.conf "
  echo "[Info] Replaced the api-server address in kind /etc/kubernetes/*.conf"

  if "$TINDER_KIND_INITED"; then
    ${kindRun} "kubectl -n kube-system delete po -l k8s-app=kube-proxy"
  fi
  kind::apply_installer_configurations
  kind::inject_update_cert_cron

  # 配置自动重启策略，开机自启动
  if [ "$localCRI" == "podman" ]; then
    podman generate systemd --name ${kindName}-control-plane > ${service_file}
    # podman generate systemd does not preserve the environment used to run
    # the installer. Keep the selected containers.conf for future boots.
    if [ -n "${CONTAINERS_CONF:-}" ]; then
      sed -i "/^\[Service\]/a Environment=\"CONTAINERS_CONF=${CONTAINERS_CONF}\"" "${service_file}"
    fi
    local os_version="$(common::get_os_release "VERSION")"
    if ! ([ "$(common::get_os_release "NAME")" == "openEuler" ] && [ "$os_version" == "22.03 LTS" -o "$os_version" == "22.03 (LTS-SP2)" -o "$os_version" == "22.03 (LTS-SP3)" ]); then
      # The Kind node is already running. Starting the generated unit with
      # --now can stop/start it under Podman, which clears /etc/cni/net.d while
      # the old kindnet pod state is retained. Only enable it for the next boot.
      systemctl daemon-reload
      systemctl enable container-${kindName}-control-plane.service
      echo "[Info] Enabled systemd container-${kindName}-control-plane.service for machine boot without restarting the running Kind node."
    fi
  fi

  TINDER_KIND_INITED=true
  misc::timing::elapse
}

function kind::destroy() {
  varFile=$1
  source $varFile

  kind delete cluster --name=${kindName}

  local etcd_data=$(yq '.nodes[0].extraMounts[] | select(.containerPath == "/var/lib/etcd") | .hostPath' "$KindConfig")
  echo "Delete etcd data in $etcd_data"
  rm -rf $etcd_data
}

function kind::inject_update_cert_cron() {
  if [ -z "${UpdateKindClusterCertScript:-}" ] || [ ! -f "$UpdateKindClusterCertScript" ]; then
    log_info "Skip temporary Kind certificate renewal timer: helper script is unavailable"
    return 0
  fi
  [ -f '/etc/systemd/system/kind-certs-renew.service' ] && return
  log_info "Injecting systemd.timer to renew Kind cluster control plane certificates"

  cat > /etc/systemd/system/kind-certs-renew.service <<EOF
[Unit]
Description=Renew Kind cluster control plane certificates

[Service]
Type=oneshot
ExecStart=$UpdateKindClusterCertScript
EOF
  cat > /etc/systemd/system/kind-certs-renew.timer <<EOF
[Unit]
Description=Timer to renew Kind cluster control plane certificates

[Timer]
OnCalendar=Mon *-*-1,2,3,4,5,6,7 03:00:00
Persistent=yes

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now kind-certs-renew.timer
}

function kind::apply_installer_configurations() {
  local kubectl="kubectl --kubeconfig $kindKubeConfigPath --context kind-${kindName}"
  local cur_time=$(date +%s)
  if $kubectl get configmap -l sha1sum="$(sha1sum "$ClusterConfigFile" | awk '{print $1}')" 2>&1 | grep -q 'No resources found'; then
    $kubectl create configmap "clusterconfig-$cur_time" --from-file="$ClusterConfigFile"
    $kubectl label configmap "clusterconfig-$cur_time" sha1sum="$(sha1sum "$ClusterConfigFile" | awk '{print $1}')"
  fi
}

function kind::ensure_ipv6_enabled() {
  for ndev in all default lo; do
    if [ "$(sysctl net.ipv6.conf.$ndev.disable_ipv6 | awk -F= '{print $2}' | tr -d ' ')" == 1 ]; then
      log_info "Set net.ipv6.conf.$ndev.disable_ipv6 = 0"
      sysctl -w net.ipv6.conf.$ndev.disable_ipv6=0 >/dev/null
    fi
  done
}

#--------------------
# 切换到kind集群的context
#--------------------
function kind::switch_to_kind_kube_conf() {
       local configPath=$1
       unset KUBECONFIG # use localhost
       #kubectl config use-context $context

       if [ ! -f $configPath ];then
         local existing_kind_kubeconfig=$( kind get kubeconfig --name=${KINDNAME} || echo "not found kind cluster" )
         if echo $existing_kind_kubeconfig | grep "apiVersion" >/dev/null 2>&1; then
           echo "$existing_kind_kubeconfig" > $configPath
           echo "generate kubeconfig for kind instance $KINDNAME successfully"
         fi
       fi

       if [ ! -f $configPath ];then
          echo "[Error] Failed to locate kube config file for kind at path: $configPath"
          exit 3
       fi
       export KUBECONFIG=$configPath
       echo "[DEBUG] kind kubeconfig file locates in $configPath"
}
#####################################
function kind::load_offline_img() {
  local varFile=$1
  source $varFile
  if [ "$OfflineFolder" != "" ]; then
    #"加载kind里所需的离线镜像"
    echo "Copying the container image required in kind"
    $localCRI cp $(common::find_newer_file "${OfflineFolder}/kubean" "kubean-*.tgz") ${kindName}-control-plane:/
    $localCRI cp $(common::find_newer_file "${OfflineFolder}/registry" "docker-registry-*.tgz") ${kindName}-control-plane:/
    $localCRI cp $(common::find_newer_file "${OfflineFolder}/registry" "minio-*.tgz") ${kindName}-control-plane:/
    $localCRI cp $(common::find_newer_file "${OfflineFolder}/registry" "chartmuseum-*.tgz") ${kindName}-control-plane:/
    #https://github.com/kubernetes-sigs/kind/issues/2477
    local f2load1=($(ls ${OfflineFolder}/kubean/*.tar))
    local f2load2=($(ls ${OfflineFolder}/registry/*.tar))
    local f2load=("${f2load1[@]}" "${f2load2[@]}")
    for i in "${!f2load[@]}"; do
       tar=${f2load[$i]}

       docker_tar_image_name=$(skopeo list-tags docker-archive:$tar |   yq '.Tags[]' | head || echo "" )  ## quay.io/minio/mc:RELEASE.2022-07-29T19-17-16Z
       if [ "$docker_tar_image_name" == "" ] ; then
         echo "cannot fetch image tags info from file: $tar when load_offline_img."
         exit 1
       fi
        if [[ $(${kindRun} " crictl images | awk '{print \$1\":\"\$2}' | grep \"$docker_tar_image_name\"  ") =~ "$docker_tar_image_name" ]] ; then
          echo "docker tar file: $tar has already been imported to kind:${kindName}. Skip import."
        else
          sched::emit "kind load image-archive $tar --name=${kindName}"
        fi
    done
    sched::wait_all_tasks

    misc::timing::elapse
  fi
}
#####################################
function kind::create_ns(){
  local ns=$1
  ${kindRun} "kubectl create ns ${ns} --dry-run=client -o yaml | kubectl apply -f -" # will have to create NS to hold secret before helm install
}
#####################################
function kind::create_pvc() {
  local name=$1
  local storage=$2
  local pv_name="pv-${name}"
  local pvc_name="pvc-${name}"
  local namespace="${name}-system"
  local kind_host_path="/home/kind/${name}"

  # create path
  ${kindRun} "mkdir -p ${kind_host_path}"
  ${kindRun} "chmod -R 777 ${kind_host_path}"

  # create pv & pvc
  cat << EOF | kubectl --context kind-${kindName} apply -f -
apiVersion: v1
kind: PersistentVolume
metadata:
  name: ${pv_name}
spec:
  storageClassName: standard
  accessModes:
    - ReadWriteOnce
  capacity:
    storage: ${storage}
  hostPath:
    path: ${kind_host_path}

---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: ${pvc_name}
  namespace: ${namespace}
spec:
  volumeName: ${pv_name}
  accessModes:
    - ReadWriteOnce
  resources:
    requests:
      storage: ${storage}

EOF
}

#####################################
function kind::install_helm() {
  echo "Entering the kind container, install helm..."
  if [ ! -f "${OfflineFolder}/kind/helm" ]; then
    $kindRun " [ \$(which helm) ] || ( curl -fsSL -o helm.tar.gz https://get.helm.sh/helm-v3.9.4-linux-$(kind::require_arch).tar.gz && tar -zxf helm.tar.gz && mv linux-$(kind::require_arch)/helm /usr/local/bin/helm -f && rm  helm.tar.gz linux-$(kind::require_arch) -rf; ) "
  else
    $localCRI cp ${OfflineFolder}/kind/helm ${kindName}-control-plane:/usr/local/bin/helm
  fi

  misc::timing::elapse
}

function kind::install_retry_util() {
  local tempfile=$(mktemp)
  cat << EOF > $tempfile
   if [ \$# -eq 0 ] ; then
     echo "no command specified for retry_util()..."
     exit 2
   fi
   for i in {1..3}
   do
      if \$* ; then
        ## if success ,then exit with 0 at once.
        echo "[\$*] successfully."
        sleep 1
        exit 0
      else
        ## just run again in next loop.
        echo "WARNING [\$*] failed, retry: \$i"
        sleep 2
      fi
   done
   echo "[\$*] failed finally."
   exit 2
EOF

  $localCRI cp $tempfile ${kindName}-control-plane:/usr/local/bin/retry_util.sh
  $kindRun "chmod +x /usr/local/bin/retry_util.sh"
  rm -f "$tempfile"

  misc::timing::elapse
}

#####################################
function kind::clear_pending_helm_release() {
  local namespace=$1
  local release=$2
  local status

  for status in pending-install pending-upgrade pending-rollback; do
    $kindRun "kubectl -n '${namespace}' delete secret -l 'owner=helm,name=${release},status=${status}' --ignore-not-found" || true
  done
}

#####################################
function kind::install_minio() {
  if [ "${OSRepoMode}" != "${MODE_BUILTIN}" ] && [ "${BinaryMode}" != "${MODE_BUILTIN}" ]; then
    echo "Skip install/upgrade builtin minio since osRepos and binaries not in ${MODE_BUILTIN} mode"
    return
  fi
  local minio_version="4.0.8"
  local minio_ns="minio-system"
  local helm_cmd="helm upgrade --install  --create-namespace --cleanup-on-fail --namespace ${minio_ns}"
  echo "Entering the kind container, installing MinIO ${minio_version}, username $MINIO_USER and password $MINIO_PASS"

  kind::create_ns  "minio-system"
  kind::create_pvc "minio" "50Gi"
  kind::clear_pending_helm_release "$minio_ns" "minio"

  if [[ "$($kindRun " helm list -A | grep deployed  | grep minio | grep  $minio_version " || echo "")" =~ "minio" ]] ; then
    echo "tinder node charts minio $minio_version has been deployed"
  else

    if [ "$OfflineFolder" == "" ]; then
      # helm repo add minio https://charts.min.io/ --force-update
      $kindRun "retry_util.sh helm repo add bitnami https://charts.bitnami.com/bitnami --force-update"
      local minio_helm_src="bitnami/minio"
      local image_repo="quay.io"
      local minio_img_par="--set image.repository=$image_repo/minio/minio --set mcImage.repository=$image_repo/minio/mc --version=${minio_version}"
    else
      local minio_helm_src="$(common::find_newer_file "${OfflineFolder}/registry/" "minio-*.tgz" | xargs basename)"
      local minio_img_par=""
    fi

    $kindRun "retry_util.sh $helm_cmd --set users[0].accessKey='${MINIO_USER}' \
                        --set users[0].secretKey='${MINIO_PASS}' \
                        --set users[0].policy='consoleAdmin' \
                        --set securityContext.runAsUser=0,securityContext.runAsGroup=0 \
                        --set mode=standalone \
                        --set service.type=NodePort \
                        --set consoleService.type=NodePort \
                        --set resources.requests.memory=200Mi \
                        --set persistence.existingClaim=pvc-minio \
                        minio ${minio_helm_src} ${minio_img_par} --wait" 2>&1> /dev/null

  fi

  misc::timing::elapse
}

#####################################
function kind::install_registry() {
  if [ "${RegistryMode}" != "${MODE_BUILTIN}" ]; then
    echo "Skip install/upgrade builtin registry since ${RegistryMode} mode"
    return
  fi
  local registry_tls=true
  local registry_ns="registry-system"
  local registry_values_prefix=""
  if [ -n "$OfflineFolder" ]; then
    # The offline 2.2.2 package is an umbrella chart whose child values are
    # nested under docker-registry.
    registry_values_prefix="docker-registry."
  fi
  local helm_cmd="helm upgrade --install  --create-namespace --cleanup-on-fail --namespace ${registry_ns}"
  echo "Entering the kind container, installing Registry..."

  kind::create_ns  "registry-system"
  kind::create_pvc "registry" "100Gi"
  kind::clear_pending_helm_release "$registry_ns" "registry"

  if [ "${registry_tls}" == "true" ] && [ "$Registry" != "" ] && [ "$RegistryMode" == "${MODE_BUILTIN}" ]; then
    local tls_secret="registry-tls"
    ${kindRun} "openssl req -x509 -nodes -newkey rsa:2048 -days 3650  -keyout /tmp/tls.key -out /tmp/tls.crt -addext \"subjectAltName=DNS:${Registry}${AdditionalSSLSubjectAltName}\" -subj \"/CN=${Registry}\""
    ${kindRun} "kubectl -n ${registry_ns} get secret ${tls_secret} || kubectl -n ${registry_ns} create secret tls ${tls_secret} --key=/tmp/tls.key --cert=/tmp/tls.crt"
    helm_cmd="$helm_cmd --set ${registry_values_prefix}tlsSecretName=${tls_secret}"
  fi

  local registry_service_type="$($kindRun "kubectl -n ${registry_ns} get svc registry-docker-registry -o jsonpath='{.spec.type}' 2>/dev/null" || true)"
  local registry_node_port="$($kindRun "kubectl -n ${registry_ns} get svc registry-docker-registry -o jsonpath='{.spec.ports[0].nodePort}' 2>/dev/null" || true)"
  if [[ "$($kindRun " helm list -A | grep deployed  | grep registry " || echo "")" =~ "registry" ]] \
     && [ "$registry_service_type" = "NodePort" ] \
     && [ "$registry_node_port" = "30443" ]; then
    echo "tinder node charts registry has been deployed."
  else

    if [ "$OfflineFolder" == "" ]; then
      # helm repo add minio https://charts.min.io/ --force-update
      $kindRun "retry_util.sh helm repo add twuni https://helm.twun.io --force-update"
      local registry_helm_src="twuni/docker-registry"
      local image_repo=docker.io
      local registry_img_par="--set image.repository=$image_repo/registry"
    else
      local registry_helm_src="$(common::find_newer_file "${OfflineFolder}/registry" "docker-registry-*.tgz" | xargs basename)"
      local registry_img_par=""
    fi

    $kindRun "retry_util.sh $helm_cmd --set ${registry_values_prefix}service.type=NodePort \
                        --set ${registry_values_prefix}service.nodePort=30443 \
                        --set ${registry_values_prefix}persistence.enabled=true \
                        --set ${registry_values_prefix}persistence.existingClaim=pvc-registry \
                        registry ${registry_helm_src} ${registry_img_par} --wait" 2>&1> /dev/null

    if [[ "${KindIPFamily}" != "ipv4" ]]; then
      # patch the service to support dual-stack
      json_patch='[{"op": "replace", "path": "/spec/ipFamilies", "value": ["IPv4", "IPv6"]}, {"op": "replace", "path": "/spec/ipFamilyPolicy", "value": "PreferDualStack"}]'
      ${kindRun} "kubectl -n registry-system patch svc registry-docker-registry --type='json' -p='${json_patch}'"
      if [ $? -ne 0 ]; then
        echo "Failed to patch the registry service to support dual-stack"
        exit 1
      else
        echo "Successfully patched the registry service to support dual-stack"
      fi
    fi

  fi
  misc::timing::elapse
}

#####################################
function kind::install_museum() {
  if [ "${ChartRepoMode}" != "${MODE_BUILTIN}" ]; then
    echo "Skip install/upgrade builtin chartmuseum since ${ChartRepoMode} mode"
    return
  fi

  local museum_tag="v0.15.0"
  local museum_ns="museum-system"
  local helm_cmd="helm upgrade --install  --create-namespace --cleanup-on-fail --namespace ${museum_ns}"
  echo "Entering the kind container, installing ChartMuseum..."

  kind::create_ns  "museum-system"
  kind::create_pvc "museum" "10Gi"
  kind::clear_pending_helm_release "$museum_ns" "chartmuseum"

  if [[ "$($kindRun " helm list -A | grep deployed  | grep museum " || echo "")" =~ "museum"  ]] ; then
    echo "tinder node charts museum has been deployed."
  else

    if [ "$OfflineFolder" == "" ]; then
      # helm repo add chartmuseum https://chartmuseum.github.io/charts --force-update
      $kindRun "retry_util.sh helm repo add chartmuseum https://chartmuseum.github.io/charts --force-update"
      local museum_helm_src="chartmuseum/chartmuseum"
      local image_repo=ghcr.io
      local museum_img_par="--set image.repository=$image_repo/helm/chartmuseum --set image.tag=${museum_tag}"
    else
      local museum_helm_src="$(common::find_newer_file "${OfflineFolder}/registry" "chartmuseum-*.tgz" | xargs basename)"
      local museum_img_par=""
    fi

    $kindRun "retry_util.sh $helm_cmd --set env.secret.BASIC_AUTH_USER=${ChartMuseum_User} \
                        --set env.secret.BASIC_AUTH_PASS=${ChartMuseum_Pass} \
                        --set service.type=NodePort \
                        --set service.nodePort=30081 \
                        --set resources.requests.memory=200Mi \
                        --set env.open.DISABLE_API=false \
                        --set env.open.AUTH_ANONYMOUS_GET=true \
                        --set persistence.enabled=true \
                        --set persistence.existingClaim=pvc-museum \
                        chartmuseum ${museum_helm_src} ${museum_img_par} --wait" 2>&1> /dev/null
  fi
  misc::timing::elapse
}

################################
###############################
function kind::replace_local_path_provisioner_location() {
  local tmpF=$(mktemp)
  kubectl --context kind-${kindName} -n local-path-storage get cm local-path-config -o yaml > $tmpF
  sed -i "s/\/var\/local-path-provisioner/\/home\/kind/g" $tmpF
  kubectl --context kind-${kindName} -n local-path-storage apply -f $tmpF
}

#################################
function kind::install_tools() {
  local varFile=$1
  source $varFile

  if ! misc::is_on_upgrade ; then
    kind::replace_local_path_provisioner_location
    kind::install_helm
    kind::install_retry_util
  fi

  sched::emit kind::install_minio
  sched::emit kind::install_registry
  sched::emit kind::install_museum
  sched::emit "kubean::install \"$kubeanVersion\" \"\" \"\" \"true\""
  sched::wait_all_tasks

  kubectl --context kind-${kindName}  wait deploy/kubean --for=condition=available -n kubean-system --timeout=120s

  misc::timing::elapse
}
#############################

function kind::log_error() {
  echo -e "\033[31m[ERROR]: $1 \033[0m"
}

function kind::log_warn() {
  echo -e "\033[33m[WARN]: $1 \033[0m"
}

function kind::skip_check_image() {
    local imageName=$1
  for needIgnore in "${IGNORE_CHECK_IMAGES[@]}"
  do
    if [[ "$imageName" == *"$needIgnore"* ]]; then
      return 0 ## yes ,need to skip
    fi
  done
  return 1 ## no , must not skip, and need to check
}

function kind::check_multi_arch_image() {
  local imageName=$1
  local image=""
  for image in "${CHECK_MULTI_ARCH_IMAGES[@]}"
  do
    if [[ "$imageName" == *"$image"* ]]; then
      return 0 ## yes ,need to skip
    fi
  done
  return 1 ## no , must not skip, and need to check
}

function kind::check_images() {
    local OfflineFolder=$1
    local TargetRegistry=$2
    local RegistryUser=$3
    local RegistryPwd=$4
    while read -r image; do
      if [[ $image != [* ]] ; then ## [redis-cluster-operator]
        if kind::skip_check_image $image ; then
           continue
        fi
        local userpass=""
        if [ -n "$RegistryUser" ] ; then
          userpass=" --username=$RegistryUser --password=$RegistryPwd "
        fi

        if kind::check_multi_arch_image $image ;then
          number=$(skopeo inspect --retry-times=3 --insecure-policy --tls-verify=false $userpass  docker://$TargetRegistry/$image --raw| grep -E amd64\|arm64| wc -l  | awk '{print int($0)}')
          if [ "$number" -eq 2 ];then
            kind::log_warn "Check multi arch image image $TargetRegistry/$image successfully"
          else
            # error
            kind::log_error "Check multi arch image $TargetRegistry/$image unsuccessfully. Maybe importing OCI data into registry failed."
            exit 1
          fi
          continue
        fi

        if ! skopeo inspect --insecure-policy --tls-verify=false $userpass  docker://$TargetRegistry/$image >/dev/null 2>&1 ; then
          # error
          kind::log_error "Check image $TargetRegistry/$image unsuccessfully. Maybe importing OCI data into registry failed."
          exit 1
        fi
      fi
    done <<<"$(cat $OfflineFolder/*/relok8s_imgs.list | sed '/^$/d')"
}

function kind::copy_oci_layout_to_registry() {
  local oci_path=$1
  local target_registry=$2
  local registry_user=$3
  local registry_pass=$4
  local image=""
  local copied=0
  local dest_auth=()
  local inspect_auth=()

  if [ -n "$registry_user" ] && [ -n "$registry_pass" ]; then
    dest_auth=(--dest-creds "${registry_user}:${registry_pass}")
    inspect_auth=(--creds "${registry_user}:${registry_pass}")
  fi

  while IFS= read -r image; do
    [ -n "$image" ] || continue
    echo "[Info] Import OCI image: $image"
    skopeo copy --all --retry-times=3 \
      --dest-tls-verify=false \
      "${dest_auth[@]}" \
      "oci:${oci_path}:${image}" \
      "docker://${target_registry}/${image}"
    skopeo inspect --retry-times=3 --tls-verify=false \
      "${inspect_auth[@]}" \
      "docker://${target_registry}/${image}" >/dev/null
    copied=$((copied + 1))
  done < <(yq -r '.manifests[].annotations."org.opencontainers.image.ref.name"' "${oci_path}/index.json")

  if [ "$copied" -eq 0 ]; then
    echo "[Error] No image references were found in ${oci_path}/index.json" >&2
    exit 1
  fi
  echo "Successfully imported ${copied} OCI images into ${target_registry}"
}

function kind::skopeo_copy_imges() {
  if [[ "${SKIP_DEPENDENCY_RESOURCES}" == "true" ]]; then
    echo "Skip push images since SKIP_DEPENDENCY_RESOURCES is true"
    return
  fi

  local varFile=$1
  source $varFile
  if [[ "${RegistryMode}" == "${MODE_OFFICIAL_SERVICE}" ]]; then
    echo "Skip push images since ${MODE_OFFICIAL_SERVICE} mode"
    return
  fi
  echo "~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~"
  echo "Push all images to ${RegistryMode} image repository"
  echo "~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~"

  # The Kubernetes-only offline package stores target-cluster images in one
  # OCI image layout instead of the legacy per-component import.sh folders.
  if [ -f "${OfflineFolder}/oci/index.json" ]; then
    kind::try_create_harbor_project
    kind::copy_oci_layout_to_registry \
      "${OfflineFolder}/oci" "$Registry" "$ExtRegistryUser" "$ExtRegistryPwd"
    misc::timing::elapse
    return
  fi

  if [[ "${InstallationMode}" == "import-artifact" ]] || [[ "${MultiArchMode}" == "true" ]]; then
    if [[ "${OfflineFolder}" == "" ]]; then
      log_warn "--offline-path is empty, so this import step (skopeo_copy_images) is skipped"
      return
    fi

    if [[ ! -f "${OfflineFolder}/.meta" ]]; then
      log_erro ".meta is not found, please check if the content of the offline package is complete"
    fi

    export TARGET_ARCH=$(yq ".arch" "${OfflineFolder}"/.meta)
    export OCI_PATH=${OfflineFolder}/oci
    export REGISTRY_ADDR=${Registry}
    export REGISTRY_USER=${ExtRegistryUser}
    export REGISTRY_PASS=${ExtRegistryPwd}
    kind::try_create_harbor_project
    image::gen_images_list "$OfflineFolder"
    image::batch_merge_multi_arch
    image::batch_show_multi_arch
    return
  fi

  # skopeo copy image from offline folder to registry
  kind::try_create_harbor_project
  common::skopeo_copy_imges_to_registry "$OfflineFolder" "$Registry" "$ExtRegistryUser" "$ExtRegistryPwd"
  kind::check_images "$OfflineFolder" "$Registry" "$ExtRegistryUser" "$ExtRegistryPwd"
  misc::timing::elapse
}

function kind::try_create_harbor_project() {
  return 0
}

function kind::try_create_harbor_project_for_chart() {
  local pingResult=$(harbor::detect_external "${ChartMuseum_Repo}")
  if [ "${pingResult}" != "true" ]; then
    echo "External charts repo configured as harbor, but not in fact"
    return 1
  fi
  local harbor_projects=("system")
  harbor::create_project_with_external_harbor "${ChartMuseum_Repo}" "${ChartMuseum_User}" "${ChartMuseum_Pass}" "${harbor_projects[*]}"
}

########################################
function kind::push_files() {
  if [[ "${SKIP_DEPENDENCY_RESOURCES}" == "true" ]]; then
    echo "Skip push files since SKIP_DEPENDENCY_RESOURCES is true"
    return
  fi

  local varFile=$1
  source $varFile
  if [ "${OSRepoMode}" == "${MODE_OFFICIAL_SERVICE}" ] && [ "${BinaryMode}" == "${MODE_OFFICIAL_SERVICE}" ]; then
    echo "Skip push ISO and OS packages since ${MODE_OFFICIAL_SERVICE} mode"
    echo "Skip push binaries since ${MODE_OFFICIAL_SERVICE} mode"
    return
  fi
  sleep 10 ## FIXME wait for local minio starting
  if [ "${OSRepoMode}" != "${MODE_NONE}" ]; then
    if [ "${OSRepoMode}" == "${MODE_BUILTIN}" ]; then
      echo "Push ISO and OS packages to ${OSRepoMode} minio"
      misc::send_ISO_to_minio "${OSRepoEndpoint}" "${MINIO_USER}" "${MINIO_PASS}" "${ISOPath}"
      misc::send_os_pkgs_to_minio "${OSRepoEndpoint}" "${MINIO_USER}" "${MINIO_PASS}" "${OSPackagePath}"
    fi
    if [ "${OSRepoMode}" == "${MODE_EXTERNAL}" ] && [ -n "${ExternalOSRepoUsername}" ]; then
      echo "Push ISO and OS packages to ${OSRepoMode} minio"
      misc::send_ISO_to_minio "${OSRepoEndpoint}" "${ExternalOSRepoUsername}" "${ExternalOSRepoPassword}" "${ISOPath}"
      misc::send_os_pkgs_to_minio "${OSRepoEndpoint}" "${ExternalOSRepoUsername}" "${ExternalOSRepoPassword}" "${OSPackagePath}"
    fi
  fi
  if [ "${BinaryMode}" == "${MODE_BUILTIN}" ]; then
    echo "Push binaries to ${BinaryMode} minio"
    misc::send_kubespray_binary_to_minio "${BinaryRepositoryURI}" "${OfflineFolder}" "${MINIO_USER}" "${MINIO_PASS}"
  fi
  if [ "${BinaryMode}" == "${MODE_EXTERNAL}" ] && [ -n "${ExternalBinaryRepoUsername}" ]; then
    echo "Push binaries to ${BinaryMode} minio"
    misc::send_kubespray_binary_to_minio "${BinaryRepositoryURI}" "${OfflineFolder}" "${ExternalBinaryRepoUsername}" "${ExternalBinaryRepoPassword}"
  fi
  misc::timing::elapse
}

########################################
function kind::push_charts() {
  echo "Skip push charts" && return

  local varFile=$1
  source $varFile

  if [ "${OfflineFolder}" == "" ] && [ "${InstallationMode}" == "import-artifact" ];then
    log_warn "--offline-path is empty, so this import step (push_charts) is skipped"
    return
  fi

  case "${ChartRepoMode}" in
    "${MODE_OFFICIAL_SERVICE}")
      echo "Skip push charts since ${MODE_OFFICIAL_SERVICE} mode"
      return
    ;;
    "${MODE_BUILTIN}")
      common::curl_upload_charts_to_museum "${ChartMuseum_Repo}" "${OfflineFolder}" \
        "${ChartMuseum_User}" "${ChartMuseum_Pass}"
    ;;
    "${MODE_EXTERNAL}")
      echo "Push charts to ${ChartRepoMode} ${ChartMuseumType}"
      if [ "${ChartMuseumType}" == "chartmuseum" ]; then
        common::curl_upload_charts_to_museum "${ChartMuseum_Repo}" "${OfflineFolder}" \
          "${ChartMuseum_User}" "${ChartMuseum_Pass}"
      elif [ "${ChartMuseumType}" == "harbor" ]; then
        kind::try_create_harbor_project_for_chart
        harbor::push_charts "${ChartMuseum_Repo}" "${ChartMuseum_User}" "${ChartMuseum_Pass}" "${OfflineFolder}"
      elif [ "${ChartMuseumType}" == "jfrog" ]; then
        common::push_charts_to_jfrog "${ChartMuseum_Repo}" "${ChartMuseum_User}" "${ChartMuseum_Pass}" "${OfflineFolder}"
      else
        echo "Unsupported chart repo type: ${ChartMuseumType}"
        exit 1
      fi
    ;;
  esac
  misc::timing::elapse
}

################
# Test Purspose
function kind::main() {
  kind_obj=$(kind::new "$ClusterName" "$KindConfig" "$OfflineFolder" "docker")
  kind::launch_kind  $kind_obj
  kind::load_offline_img  $kind_obj
  kind::install_tools  $kind_obj
  kind::skopeo_copy_imges $kind_obj
  kind::push_files $kind_obj
}
