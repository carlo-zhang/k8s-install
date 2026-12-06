#!/bin/bash

##################
#Help utils
#################

# Example of Input: 
# - 1,2,3,5
# - 3+
#   4
#
# Output: print the array with sorted
#######################################
function common::parseStepSeq(){
  local input=$1
  local SeqEnds=$2 #the end number of the sequence (max number)
  local stepsToRun=()
  local sortedArr=()
  if [[ "$input" =~ "+" ]];then
     local startStage=$(echo $input | awk -F'+' '{print $1} ')
     stepsToRun=( $(seq $startStage $SeqEnds) )
  else
    IFS=',' read -r -a stepsToRun <<< "$input"
    unset IFS
  fi
  IFS=$'\n' sortedArr=($(sort -n <<<"${stepsToRun[*]}"))
  unset IFS

  echo " ${sortedArr[*]} "
}

########################################
function common::skopeo_copy_imges_to_registry() {
    local OfflineFolder=$1
    local TargetRegistry=$2
    local RegistryUser=$3
    local RegistryPwd=$4
    local folders=($(ls -d $OfflineFolder/*/))
    local fail=0
    local pidArray=()
    local subFolderArray=()
    local logFolder=$(mktemp -d -p "${TMP_ROOT}")
    # Every folder runs in background.
    for f in ${folders[*]}; do
      if [ -f "$f/import.sh" ];then
         #"推送 $f 所需镜像到本地仓库"
         echo "[Info] Pushing the images required by $f to local registry.."
         #"skopeo from local $f tar files into temporary registry."
         pushd $f > /dev/null ;
         local basename="$(basename $f)" #get basename of the path
         local importCmd=""
         if [ "$RegistryUser" != "" ] && [ "$RegistryPwd" != "" ];then
           echo "skopeo login to $TargetRegistry"
           importCmd="skopeo login $TargetRegistry -u $RegistryUser -p $RegistryPwd --tls-verify=false && "
         fi
         # NOTE: skopeo login should run with import.sh in same session
         importCmd=" $importCmd      bash import.sh $TargetRegistry &> ${logFolder}/${basename}.log ; " # running background
         bash -c "$importCmd" & # execute command, run background
         pidArray=(${pidArray[@]} $!)
         subFolderArray=(${subFolderArray[@]} ${basename})
         popd > /dev/null;
      else
         echo "[Debug] skip folder $f which no images inside .."
      fi
    done
    echo "[Info] Waiting for skopeo_copy_images jobs to be completed... please be patient. It will take up to 20~50 mins (depends on network and disk performance)"
    echo "[Info] You can also refer to skopeo-copy logs in ${logFolder} while waiting !"
    export skopeo_copy_pids="${pidArray[*]}"
    for (( i=0; i<${#pidArray[@]}; i++));do
      local bgJob=${pidArray[$i]}
      local subfolder=${subFolderArray[$i]}
      local exitCode=0
      wait $bgJob || exitCode=$? # wait !!
      #echo "[DEBUG] import subfolder $subfolder thread PID : $bgJob completed... log file in ${logFolder}/${subfolder}.log"
      if [ $exitCode -ne 0 ];then
         echo "[Error] Background job $bgJob failed for sub folder $subfolder image pushing  , exit code $exitCode !, detail log in ${logFolder}/${subfolder}.log"
         echo "        Log detail for $subfolder:"
         echo "$(tail -n 30 ${logFolder}/${subfolder}.log)"
         fail=1
      fi
    done
    if [ $fail -ne 0 ];then
      echo "[Error] As above, common::skopeo_copy_imges_to_registry Failed ! target registry ($TargetRegistry)"
      exit 3
    fi
    local copiedCounts=$(grep "Writing manifest to image destination" $logFolder/*.log| wc -l)
    echo "🎉  Successfully migrate $copiedCounts images from local folder($OfflineFolder) to remote registry($TargetRegistry) ! "
}

function common::terminate_skopeo_copy() {
  if [ -z "${skopeo_copy_pids}" ]; then
    return 0
  fi
  for pid in ${skopeo_copy_pids}; do
    local children=($(ps -opid=,ppid= | awk "\$2==${pid} {print \$1}"))
    for child in ${children[*]}; do
      kill $child || true
    done
    if [ "$(ps -e -opid= | awk "\$1==${pid}")" != "" ]; then
      kill $pid || true
    fi
  done
}

########################################
function common::curl_upload_charts_to_museum() {
    local TargetMuseum=$1
    local OfflineFolder=$2
    local authUser=$3
    local authPassword=$4
    local folders=($(ls -d ${OfflineFolder}/*))
    local auth=""
    [ -n "$authUser" ] && [ -n "$authPassword" ] && auth="-u $authUser:$authPassword"
    for f in ${folders[*]}; do
      for chart_pkg in ${f}/*.tgz; do
        if [[ "${chart_pkg}" == *"*"* ]]; then
          continue
        fi
        if curl ${auth} --data-binary "@${chart_pkg}" ${TargetMuseum}/api/charts -ksS 2>&1 | grep -v -E 'saved":true|already exists'; then
          echo "Uploading chart ${chart_pkg} failed!"
          return 1
        else
          echo "Uploading chart ${chart_pkg} successful."
        fi
      done
    done

    echo "🎉  Successfully upload chart packages to chart repository(${TargetMuseum}) ! "
}

########################################
function common::push_charts_to_jfrog {
  local repo=$1
  local user=$2
  local pass=$3
  local offline_dir=$4

  local folders=($(ls -d ${offline_dir}/*))
  local auth=""
  [ -n "$user" ] && [ -n "$pass" ] && auth="-u $user:$pass"
  for f in ${folders[*]}; do
    for chart_pkg in ${f}/*.tgz; do
      if [[ "${chart_pkg}" == *"*"* ]]; then
        continue
      fi
      if curl ${auth} -ksS -X PUT "${repo}/$(basename ${chart_pkg})" -T "${chart_pkg}" 2>&1 | sed ':a;N;$!ba;s/\n//g' | grep -v '"created"'; then
        echo "Uploading chart ${chart_pkg} failed!"
        return 1
      else
        echo "Uploading chart ${chart_pkg} successful."
      fi
    done
  done

  echo "🎉  Successfully upload chart packages to chart repository(${repo}) ! "
}

####################################
# Check version comparison arguments
# Returns 1 if any argument is empty
####################################
function common::_check_version_args() {
  if [ -z "$1" ] || [ -z "$2" ]; then
    echo "[Error] Version comparison requires two non-empty arguments, got: '$1' and '$2'" >&2
    return 1
  fi
}

####################################
# Less or equal , true for $1 <= $2
#
# Usage:
#
# if $(common::version_le "1.1.0" "1.1.1"); then
#    echo "yes, <="
# fi
# the echo will be show up
#
###################################
function common::version_le() {
  # <=
  common::_check_version_args "$1" "$2" || return 1
  [ "$1" == "$2" ] && return || [ "$(semver2::semver_compare "$1" "$2")" == -1 ]
}
function common::version_lt() {
  # <
  common::_check_version_args "$1" "$2" || return 1
  [ "$1" == "$2" ] && return 1 || common::version_le $1 $2
}
function common::version_ge() {
  # >=
  common::_check_version_args "$1" "$2" || return 1
  [ "$1" == "$2" ] && return || [ "$(semver2::semver_compare "$1" "$2")" == 1 ]
}
function common::version_gt() {
  # >
  common::_check_version_args "$1" "$2" || return 1
  [ "$1" == "$2" ] && return 1 || common::version_ge $1 $2
}

####################################
# Get the latest chart version according to helmSrc, i.e.
#   1. online  helmSrc: hwameistor/hwameistor
#   2. offline helmSrc: xxx/hwameistor/hwameistor/hwameistor-v0.3.6.tgz
####################################
function common::get_latest_chart_version() {
    helmSrc=$1
  [[ "$helmSrc" =~ .*"tgz".* ]] && latestVersion=$(helm show chart $helmSrc | grep "version" | awk '{print $2}') || \
  latestVersion=$(helm search repo $helmSrc | awk '{print $2}' | tail -1)
  echo $latestVersion
}

###################################
#
# execute command and dump output ONLY when command fails
#
##################################
function common::exec_hidden_output(){
   if [ "$DRY_RUN" == "true" ];then
     # do not execute, just print
     echo "$@"
     exit 0
   fi
   if [ $# -eq 0 ] ; then
     echo "[Error] no command specified for common::exec_hidden_output()..."
     exit 2
   fi
   common::check_values_file "$@"
   common::fix_helm_operation_in_progress "$@" || true
   local tmpLog=$(mktemp)
   local helmUpgradeRevisions=${REVISION_UPGRADE_FILE}

   # parse chartName and namespace
   chartName=$(echo "$*" | awk 'BEGIN {found_upgrade=0} {for (i=1; i<=NF; i++) {if ($i == "helm" && $(i+1) == "upgrade") {found_upgrade=1; i+=1} else if (found_upgrade && $i !~ /^-/) {print $i; exit}}}')
   namespace=$(echo "$*" | grep -oE '(-n|--namespace) +[^ ]+' | awk '{print $2}')

   # get revision of the chart
   preRevision=$(helm history "$chartName" -n "$namespace" 2>/dev/null | tail -n 1 | awk '{print $1}')
   set +e
   eval "$@" &> $tmpLog
   local status=$?
   set -e

    # get revision after upgrade
   postRevision=$(helm history "$chartName" -n "$namespace" 2>/dev/null | tail -n 1 | awk '{print $1}')
    # if revision changed，record it.
   if [[ -n "$preRevision" && -n "$postRevision" && "$preRevision" -ne "$postRevision" ]]; then
     echo "$chartName,$preRevision" >> $helmUpgradeRevisions
   fi

   if [ $status -ne 0 ];then
      echo "[Error] Failed to do $1. detail logs as below:"
      set +x
      echo "$(cat $tmpLog)"
      set -x
      rm -f $tmpLog
      exit 3
   fi
   echo "Successfully $*"
   rm -f $tmpLog
   set -e
}


##########################
# get the latest revision file from the archive directory
# return: the latest revision file path
##########################
function common::get_latest_revision_file() {
  local archive_dir="${REVISION_ARCHIVE_DIR}"
  
  # ensure archive directory exists
  if [[ ! -d "$archive_dir" ]]; then
    echo "directory $archive_dir does not exist" >&2
    return 1
  fi
  
  # check if the directory is empty
  if [[ -z "$(ls -A "$archive_dir" 2>/dev/null)" ]]; then
    echo "directory $archive_dir is empty, no available version record file" >&2
    return 1
  fi

  local latest_file=$(find "$archive_dir" -type f -name "*.txt" -print0 | xargs -0 ls -t 2>/dev/null | head -n 1)
  
  if [[ -n "$latest_file" ]]; then
    echo "$latest_file"
    return 0
  else
    echo "no matching version record file found" >&2
    return 1
  fi
}

##########################
# archive the current revision file to the specified directory
# return: 0 if successful, 1 if failed
##########################
function common::archive_revision_file() {
  local source_file="${1:-${REVISION_UPGRADE_FILE}}"
  local archive_dir="${REVISION_ARCHIVE_DIR}"
  
  # check if the source file exists and is not empty
  if [[ ! -f "$source_file" ]]; then
    echo "WARNING: source file $source_file does not exist, no need to archive"
    return 0
  fi
  
  # ensure archive directory exists
  mkdir -p "$archive_dir"
  
  # use current timestamp to create a unique filename
  local timestamp=$(date +%Y%m%d_%H%M%S)
  local archive_file="${archive_dir}/${timestamp}.txt"
  
  # move the file to the archive directory
  if mv "$source_file" "$archive_file"; then
    echo "archive file from $source_file to $archive_file successfully"
    return 0
  else
    echo "archive file from $source_file to $archive_file failed" >&2
    return 1
  fi
}

common::check_values_file() {
  local arg=""
  local values_file=""
  local expect_values_file=false

  for arg in "$@"; do
    if $expect_values_file; then
      values_file="$arg"
      break
    fi
    case "$arg" in
      -f|--values)
        expect_values_file=true
        ;;
      -f=*|--values=*)
        values_file="${arg#*=}"
        break
        ;;
    esac
  done

  if [ -n "$values_file" ]; then
    if [ -f "$values_file" ]; then
      return 0
    fi
    echo "[Error] Helm values file does not exist: $values_file" >&2
    exit 1
  fi

  if [ -n "${CHART_VALUES_ERROR_LOG:-}" ] && [ -s "$CHART_VALUES_ERROR_LOG" ]; then
    cat "$CHART_VALUES_ERROR_LOG" >&2
  else
    echo "[Error] Helm command must specify -f/--values" >&2
  fi
  exit 1
}

function common::fix_helm_operation_in_progress() {
    result="$*"
    result="${result/helm /}"
    result="${result/upgrade /}"
    result="${result/--install /}"
    result="${result/--create-namespace /}"
    result="${result/--cleanup-on-fail /}"
    namespace=$(echo $result | grep -o -E '\-n\s+\S+|\--namespace\s+\S+')
    result=${result/"$namespace"/}
    namespace="${namespace/-n /}"
    namespace="${namespace/--namespace /}"
    chartName=$(echo "$result" | xargs | awk '{print $1}')
    if [[ "$chartName" == -* ]] ; then
      return
    fi
    if [[ "$namespace" == -* ]] ; then
      return
    fi
    if [[ "$chartName" == /* ]] ; then
      return
    fi
    if [[ "$namespace" == /* ]] ; then
      return
    fi
    ## 5         Thu Sep 21 15:14:45 2023  pending-upgrade  kubean-v0.9.0  v0.9.0       Preparing upgrade
    version=$(helm history $chartName -n $namespace 2>/dev/null | grep "pending" | awk '{print $1}' | xargs | awk '{print $1}')
    if [ -z "$version" ]; then
      return
    fi
    secretName=$(kubectl get -n ${namespace} secret  | grep sh.helm.release | grep "sh\.helm\.release\.v1\.$chartName\.v$version" | awk '{print $1}' | sort -r | xargs | awk '{print $1}')
    if [ -z "$secretName" ]; then
      return
    fi
    log_warn "delete secret $secretName in ${namespace} to fix helm operation in progress"
    kubectl delete secret $secretName -n $namespace
}

function common::find_newer_file() {
  local search_path=$1
  local file=$2
  local ignorecase=${3:-"false"}

  local name_opt="-name"
  if [ "${ignorecase}" == "true" ]; then
    name_opt="-iname"
  fi

  find "${search_path}" -type f ${name_opt} "${file}" -printf '%C@ %p\n' | sort -nr | awk 'NR==1 {print $2}'
}

# usage: common::exec_with_retry <retry_times> <retry_interval_duration> <cmd...>
function common::exec_with_retry {
  local retry_times=$1
  local retry_interval_duration=$2
  local cmd="${*:3}"
  local i

  for ((i=0; i<retry_times; i++)); do
    echo "Attempt $((i+1)) of retry_times: Running command '$cmd'"
    local res=$(eval "$cmd"); [ "$res" == "0" ] && return 0 || echo "$res"
    sleep $retry_interval_duration
  done

  echo "Command '$cmd' failed after $retry_times attempts"
  return 1
}

#============================#
###### log Functions ######
#============================#

WHITE="\033[0m"
RED="\033[31m"
GREEN="\033[32m"
CYAN="\033[36m"

function log_warn() {
  echo -e "${GREEN}[WARN]\t${WHITE} $*${WHITE}"
}

function log_info() {
  echo -e "${CYAN}[INFO]\t${WHITE} $*${WHITE}"
}

function log_erro() {
  echo -e "${RED}[ERRO]\t${WHITE} $*${WHITE}" 1>&2
  exit 1
}

####################################
# Set empty resources
#
# Arguments:
#   component_resources_prefix_list
########################################
function common::set_empty_resources() {
  component_resources_prefix_list="$@"
  local result=""
  for i in $component_resources_prefix_list; do
      result=" $result --set $i.resources.limits.cpu=0 --set $i.resources.limits.memory=0 --set $i.resources.requests.cpu=0 --set $i.resources.requests.memory=0 "
  done
  echo "$result"
}

####################################
# Set empty istio sidecar resources
#
# Arguments:
#   component_resources_prefix_list
########################################
function common::set_empty_istio_sidecar_resources() {
  component_resources_prefix_list="$@"
  local result=""
  for i in $component_resources_prefix_list; do
      result=" $result --set $i.podAnnotations.\"sidecar.istio.io/proxyCPU\"=0m --set $i.podAnnotations.\"sidecar.istio.io/proxyCPULimit\"=0m --set $i.podAnnotations.\"sidecar.istio.io/proxyMemory\"=0Mi --set $i.podAnnotations.\"sidecar.istio.io/proxyMemoryLimit\"=0Mi "
  done
  echo "$result"
}

function common::get_os_release() {
  local field=$1
  awk -F= "/^${field}=/ {print \$2}" /etc/os-release | sed 's/^"//;s/"$//'
}

function common::setup_path_env() {
  [ -d "/opt/k8s-install/bin" ] && export PATH="/opt/k8s-install/bin:$PATH" || true
}

function common::is_cloud_mode(){
  if [ "$ProductInstallationMode" == "cloud" ]; then
    return 0
  else
    echo "[Info] Not cloud mode, skip it."
    return 1
  fi
}

function common::normalize_arch() {
  local arch=$(uname -m)
  if [ "$arch" == "x86_64" ]; then
    echo "amd64"
  elif [ "$arch" == "aarch64" ]; then
    echo "arm64"
  else
    echo "$arch"
  fi
}
