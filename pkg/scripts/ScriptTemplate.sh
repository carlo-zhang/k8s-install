#!/bin/bash -ex
set -e

#######################################
# Coding Style : https://google.github.io/styleguide/shellguide.html#s1.2-when-to-use-shell
#######################################


####################################
# Function Definition
###################################
{{ template "sched.sh" . }}
{{ template "kind_vermap.sh" . }}
{{ template "common_utils.sh" .}}
{{ template "skip_check_image.sh" .}}
{{ template "check_multi_arch_image.sh" .}}
{{ template "kind_utils.sh" .}}
{{ template "kubean_utils.sh" . }}
{{ template "k8s_helpers.sh" . }}
{{ template "import_iso.sh" .}}
{{ template "import_images.sh" .}}
{{ template "image_utils.sh" .}}
{{ template "semver2.sh" .}}
#######################################
# Show Logo
######################################

######################################
# Initialize something which must be done before running the script
common::setup_path_env
######################################

#########################################
# Argument and Global Variables
#########################################

if [ "$DebugMode" == "true" ];then
  echo "==========Input Parameters From Env Variables: ========="
  echo "InstallerVersion  = ${InstallerVersion}"
  echo "ISOPath           = ${ISOPath}"
  echo "OSPackagePath     = ${OSPackagePath}"
  echo "OfflineFolder     = ${OfflineFolder}"
  echo "ExternalOSRepoEndpoint = ${ExternalRepoEndpoint}"
  echo "ExternalOSRepoUsername = ${ExternalRepoUsername}"
  echo "ExternalOSRepoPassword = ${ExternalRepoPassword}"
  echo "InstallationMode  = ${InstallationMode}"
  echo "DebugMode         = ${DebugMode}"
  echo "MultiArchMode     = ${MultiArchMode}"
  echo "MinimizedReplicas = ${MinimizedReplicas}"
  echo "BootstraperNodeIP = ${BootstraperNodeIP}"
  echo "LoadBalancer      = ${LoadBalancer}"
  echo "SourceIP          = ${SourceIP}"
  echo "OSRepoMode        = ${OSRepoMode}"
  echo "BinaryMode        = ${BinaryMode}"
  echo "ChartRepoMode     = ${ChartRepoMode}"
  echo "RegistryMode      = ${RegistryMode}"
  echo "Registry          = ${Registry}" # either Builtin Registry or external Registry/Harbor
  echo "RegistryUser      = ${RegistryUser}"
  echo "RegistryPwd       = ${RegistryPwd}"
  echo "ChartMuseumType   = ${ChartMuseumType}"
  echo "ChartMuseum       = ${ChartMuseum}"
  echo "ChartMuseumUser   = ${ChartMuseumUser}"
  echo "ChartMuseumPwd    = ${ChartMuseumPwd}"
  echo "StepSequence      = ${StepSequence}"
  echo "ClusterName       = ${ClusterName}"
  echo "KindConfig        = ${KindConfig}"
  echo "KubeanConfFile    = ${KubeanConfFile}" #使用go代码渲染过的kuBean的config文件
  echo "MasterNodeHA      = ${MasterNodeHA}"
  echo "KindIPFamily      = ${KindIPFamily}"
  echo "KindExternalIpPort       =${KindExternalIpPort}"
  echo "AddonOfflinePackagePath  =${AddonOfflinePackagePath}"
  echo "AddonMultiArchPath =${AddonMultiArchPath}"
  echo "TotalSteps       = ${TotalSteps}"
  echo "BinaryRepository = ${BinaryRepository}"
  echo "ImageRepoAddressForAuth = ${ImageRepoAddressForAuth}"
  echo "AuthUserNameForAuth = ${AuthUserNameForAuth}"
  echo "AuthPasswordBase64ForAuth = ${AuthPasswordBase64ForAuth}"
  echo "SCHED_ENABLED        = ${SCHED_ENABLED}"
  echo "SCHED_MAX_RUNNERS        = ${SCHED_MAX_RUNNERS}"
  echo "IsOnUpgrade                = ${IsOnUpgrade}"
  echo "TargetPlatform   = ${TargetPlatform}"
  echo "K8SVersion      = ${K8SVersion}"
  echo "UseExternalDNSServer = ${UseExternalDNSServer}"
  echo "AdditionalSSLSubjectAltName = ${AdditionalSSLSubjectAltName}"
  echo "--------------------------------------"
  set -x
fi
####################
## Global Variables
####################
INSTALL_DATA_PATH="/var/lib/k8s-install"

REVISION_UPGRADE_FILE="${INSTALL_DATA_PATH}/helm_upgrade_revisions.txt"
REVISION_ROLLBACK_FILE="${INSTALL_DATA_PATH}/helm_rollback_revisions.txt"
REVISION_ARCHIVE_DIR="${INSTALL_DATA_PATH}/helm_revisions"

TMP_ROOT="${INSTALL_DATA_PATH}/tmp"
mkdir -p "${INSTALL_DATA_PATH}"
mkdir -p "${TMP_ROOT}"
export SCHED_DATA_ROOT="${TMP_ROOT}"
if [ "${ClusterName}" == "" ];then
    ClusterName="cluster"
fi
: "${KindInstanceName:=k8s-installer}"
: "${TinderResourcesMountPath:=/var/lib/k8s-install/kind}"
: "${KindConfig:=/tmp/kind_config.yaml}"
: "${KubeanConfFile:=/tmp/KubeanConfig.yaml}"
export KINDNAME=$KindInstanceName

#KIND_CONTEXT=kind-$KINDNAME
KIND_KUBE_CFG="${INSTALL_DATA_PATH}/kind-${KINDNAME}.kube-conf"
# For compatibility, if the kube-conf file on /tmp exists, we will move and use it
if [ -f "/tmp/kind-${KINDNAME}.kube-conf" ];then
  mv "/tmp/kind-${KINDNAME}.kube-conf" "${KIND_KUBE_CFG}"
fi
KUBEAN_VER=${KubeanVersion:?KubeanVersion is required}
StillUseEtcHosts="true" #FIXME, this should be an option to user
[ "$ChartMuseumType" == "harbor" ] && ChartRepo="${ChartMuseum}/chartrepo/system" || ChartRepo="${ChartMuseum}"
ChartRepoAuth=""
if [ -n "$ChartMuseumUser" ]; then
  ChartRepoAuth="--username ${ChartMuseumUser} --password ${ChartMuseumPwd}"
fi
mkdir -p "$TinderResourcesMountPath/etcd"
[ -z "$(ls -A $TinderResourcesMountPath/etcd)" ] && TINDER_KIND_INITED=false || TINDER_KIND_INITED=true

if [ -n "${UpdateKindClusterCertScript:-}" ] && [ -f "$UpdateKindClusterCertScript" ]; then
  cp -fp "$UpdateKindClusterCertScript" "${INSTALL_DATA_PATH}/update-kind-cluster-cert.sh"
  UpdateKindClusterCertScript="${INSTALL_DATA_PATH}/update-kind-cluster-cert.sh"
  chmod u+x "$UpdateKindClusterCertScript"
fi

declare -a subTaskPidToClean ## global var. subTask to clean when exit

sched::startup

####################################
# Determine which steps to run
###################################
# Override the steps according to installation Mode
if [ "$InstallationMode" == "management-cluster-create" ];then
  StepSequence="1,2,3,4,5,6,7"
fi
stepsToRun=( $(common::parseStepSeq "$StepSequence" "$TotalSteps") )
if [ "$InstallationMode" == "install-app" ];then
  #If install-app with -j N+, it will be overlap with with 8~12
  StepSequence="4,8,9,10,11,12,13"
  if [ "${TargetPlatform}" == "openshift" ]; then
    StepSequence+=",7"
  fi
  #求交集: 8~12 和 N+ 的交集
  candidate2=( $(common::parseStepSeq "$StepSequence" "$TotalSteps") )
  IFS=$'\n' tempArr=( ${stepsToRun[@]} ${candidate2[@]} )
  unset IFS
  intersection=( $(printf "%s\n" "${tempArr[@]}"|sort| uniq -d ) )
  stepsToRun=( $(printf "%s " "${intersection[@]}") )
fi

maxStepID="${stepsToRun[-1]}"
currentStep="NA"
totalSuccess=false
push_addon_charts_error=false
###################################
# Major Logic starts here
###################################
misc::timing::start

CONTEXT_FOLDER=$(mktemp -d)
################
# Save clusters: kind-my-cluster-installer/my-cluster kubeconfig context into ~/.kube/config
###############
function save_kubeconfig_context() {
  if [ "$(ls -A ${CONTEXT_FOLDER})" ]; then
      #echo "[Info] Cluster Config detected inside $CONTEXT_FOLDER. Performing kube-config merging job.."
      local configs_cluster="$( find $CONTEXT_FOLDER -type f | sed ':a;N;s/\n/:/;ba')"
      local all_configs=($configs_cluster:$KIND_KUBE_CFG:"~/.kube/config") # append
      export KUBECONFIG="$all_configs"
      #echo "[Debug] cluster list : $(kubectl config get-clusters)"
      if [ -f ~/.kube/config ]; then
        mv ~/.kube/config ~/.kube/config.bak
      fi
      kubectl config view --flatten > ~/.kube/config
      chmod g-rw ~/.kube/config
      chmod o-r ~/.kube/config
  else
      : #echo "[Debug] ${CONTEXT_FOLDER} is empty, skip save_kubeconfig_context()."
  fi
}

function configure_kubectl_completion() {
  if ! command -v kubectl >/dev/null 2>&1; then
    log_warn "kubectl is unavailable; skip shell completion setup"
    return 0
  fi

  local completion_installed=false
  if mkdir -p /etc/bash_completion.d 2>/dev/null && \
     kubectl completion bash > /etc/bash_completion.d/kubectl.tmp 2>/dev/null; then
    mv /etc/bash_completion.d/kubectl.tmp /etc/bash_completion.d/kubectl
    chmod 0644 /etc/bash_completion.d/kubectl
    completion_installed=true
    echo "[Info] Installed kubectl Bash completion: /etc/bash_completion.d/kubectl"
  else
    rm -f /etc/bash_completion.d/kubectl.tmp 2>/dev/null || true
    log_warn "Unable to install system-wide kubectl Bash completion"
  fi

  local zsh_completion_dir=""
  for candidate in /usr/local/share/zsh/site-functions /usr/share/zsh/site-functions; do
    if [ -d "$candidate" ] && [ -w "$candidate" ]; then
      zsh_completion_dir=$candidate
      break
    fi
  done
  if [ -n "$zsh_completion_dir" ] && \
     kubectl completion zsh > "$zsh_completion_dir/_kubectl.tmp" 2>/dev/null; then
    mv "$zsh_completion_dir/_kubectl.tmp" "$zsh_completion_dir/_kubectl"
    chmod 0644 "$zsh_completion_dir/_kubectl"
    completion_installed=true
    echo "[Info] Installed kubectl Zsh completion: $zsh_completion_dir/_kubectl"
  fi

  if [ "$completion_installed" != true ]; then
    log_warn "kubectl completion was not installed; run 'source <(kubectl completion bash)' in the current shell"
  fi
  return 0
}

function print_addon_error_msg() {
  if [ "$push_addon_charts_error" == "true" ]; then
    log_warn "[!] upload addon charts data unsuccessfully"
  fi
}

################
# CleanUP
###############
function cleanup() {
  echo "cleanup"
  set +ex
  #echo "[Info] Doing Cleanup........................................................."
  common::terminate_skopeo_copy
  sched::shutdown

  common::archive_revision_file

  if [ "$InstallationMode" != "install-app" ] && [ "$InstallationMode" != "import-artifact" ]; then
    kind::switch_to_kind_kube_conf "$KIND_KUBE_CFG"
    kubean::switchToK8sContext "${ClusterName}" "${CONTEXT_FOLDER}"
  fi

  if [[ "${InstallationMode}" == "import-artifact" ]] || [[ "${InstallationMode}" == "import-addon" ]]; then
    image::batch_remove_manifests
  fi

  local OpPrompt="installation"
  if [ "$IsOnUpgrade" == "true" ]; then
    OpPrompt="upgrade"
  fi

  save_kubeconfig_context
  if [ "$totalSuccess" == "true" ];then
    echo "Kubernetes $OpPrompt completed successfully."
    rm -rf "${TMP_ROOT}"
  elif [ "$currentStep" != "NA" ];then
    echo "--------------------------------------"
    echo "Kubernetes $OpPrompt failed at step [$currentStep]."
    echo ""
    if [ "$IsOnUpgrade" != "true" ]; then
      echo "You can add -j${currentStep}+ to your $OpPrompt command to retry from last step."
    fi
    echo "--------------------------------------"
  fi
  rm -rf $CONTEXT_FOLDER
  #echo "Bye"
}
trap cleanup EXIT

######### 准备Kind 集群 #########################
# Lauch Kind CLuster as fire tinder


stepRangeRegex=" 1 | 2 | 3 | 4 | 5 " # space around is necessary
if [[ " ${stepsToRun[*]} " =~ $stepRangeRegex  ]] ;then
  kind_obj=$(kind::new "$KINDNAME" "$KindConfig" "$KIND_KUBE_CFG"  "$KUBEAN_VER" "$OfflineFolder" \
                       "docker" "$RegistryMode" "$Registry" "$RegistryUser" "$RegistryPwd" \
                       "$ChartMuseumUser" "$ChartMuseumPwd" "$ChartMuseum" "${BinaryMode}" "${OSRepoMode}" \
                       "${BinaryRepository}" "${ChartRepoMode}")
  if [[ " ${stepsToRun[*]} " =~ " 1 " ]];then
    currentStep=1
    if [ "$InstallationMode" = "cluster-reset" ]; then
      kind::destroy "$kind_obj"
      totalSuccess=true
      exit 0
    fi
    if ${UpdateKindCertsImmediately:-false}; then
      bash $UpdateKindClusterCertScript
      kind::inject_update_cert_cron
      totalSuccess=true
      exit 0
    fi
    kind::launch_kind       "$kind_obj"
    kind::load_offline_img  "$kind_obj"
  fi
  # switch KUBECONF to kind
  if [ "${InstallationMode}" != "install-app" ]; then
    kind::switch_to_kind_kube_conf "$KIND_KUBE_CFG"
  fi

  if [[ " ${stepsToRun[*]} " =~ " 2 " ]];then
    currentStep=2
    kind::install_tools     "$kind_obj"
  fi
  if [[ " ${stepsToRun[*]} " =~ " 3 " ]];then
    currentStep=3
    kind::push_files "$kind_obj"
  fi
  if [[ " ${stepsToRun[*]} " =~ " 4 " ]];then
    currentStep=4
    kind::skopeo_copy_imges "$kind_obj"
  fi
  if [[ " ${stepsToRun[*]} " =~ " 5 " ]];then
    currentStep=5
    kind::push_charts "$kind_obj"
  fi
fi


if [[ " ${stepsToRun[*]} " =~ " 6 " ]];then
  currentStep=6
  kind::switch_to_kind_kube_conf "$KIND_KUBE_CFG" # switch ctx to Kind.
  if ${UpdateKubeconfImmediately:-false}; then
    kubean::create_update_kubeconf_task "$ClusterName" "job" 
    kubean::create_update_kubeconf_task "$ClusterName"
    totalSuccess=true
    exit 0
  fi
  echo "🔔 Kubean inside Kind: Start to install/upgrade/reset global cluster 🌹..."
  kubean::check_target_k8s_version_file_available "$BinaryMode" "$BinaryRepository" "$K8SVersion"
  kubean::check_target_k8s_version_image_available  "$RegistryMode" "$Registry" "$K8SVersion" "$RegistryUser" "$RegistryPwd"
  kubean::runKuBeanOps "$ClusterName" "$KubeanConfFile" "$K8SVersion"
  kubean::create_update_kubeconf_task "$ClusterName"

  echo "🔔 Validating the newly created Kubernetes cluster..."
  kubean::switchToK8sContext "$ClusterName" "$CONTEXT_FOLDER"
  kubean::check_cluster_status
  kubectl get nodes -o wide
  configure_kubectl_completion
  echo "✅ Kubernetes cluster validation passed. K8s-only installation is complete."
fi

totalSuccess=true
