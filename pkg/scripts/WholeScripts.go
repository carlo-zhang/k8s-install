package scripts // package which this file belongs to

// define string variable of shell content
var WholeScripts = `#!/bin/bash -ex
set -e

#######################################
# Coding Style : https://google.github.io/styleguide/shellguide.html#s1.2-when-to-use-shell
#######################################


####################################
# Function Definition
###################################
## ================= README =======================
## Important: 
##   The scheduler can only be enabled when SCHED_ENABLED=1.
##   If not, all task emited run serially as normal rather than exit with error.
## ------------------------------------------------
## Usage example:
##   If you want sleep 10 seconds in background:
##     source sched.sh ## Import all things of sched.sh into current shell proccess.
##     sched::startup ## Startup scheduler
##     sched::emit "sleep 10" ## Emit a task to scheduler
##     sched::wait_all_tasks ## Block current proccess for waiting tasks. Optional, if absent, tasks have still be running in background
##     sched::shutdown ## Shutdown scheduler
## ------------------------------------------------
## Exposed environment variables show as below:
##   1. SCHED_ENABLED
##        Enable or disable scheduler
##        1 -> enable, 0 -> disable
##   2. SCHED_MAX_RUNNERS
##        Max parrallel task counts. Must be great than 0. Default (2 * cpu cores)
##   3. SCHED_DEBUG
##        Enable or disable scheduler debug log
##        1 -> enable, 0 -> disable
##   4. SCHED_ALLOW_FAILED
##        Allow or disallow failed task. Default 0
##        1 -> allow, 0 -> disallow
## ------------------------------------------------
## Exposed functions show as below:
##   1. sched::startup
##        Start scheduler
##   2. sched::shutdown
##        Stop scheduler
##   3. sched::emit
##        Emit a task to scheduler which would select a task to execute asynchronously
##   4. sched::wait_all_tasks_and_exit
##        Wait all tasks complete or any error occurred, and exit the calling proceess
##   5. sched::wait_all_tasks
##        Wait all tasks complete or any error occurred, only exit the calling proccess when error occurred
## ================================================

function sched::startup() {
  readonly SCHED_ENABLED=${SCHED_ENABLED:-1}
  if ! sched::is_enabled; then
    sched::log_warn "Scheduler is disabled, switch to serial mode"
    return
  fi

  readonly SCHED_DATA_ROOT=${SCHED_DATA_ROOT:-$(mktemp -d)}
  readonly SCHED_TASK_HOLDER=$(mktemp -p ${SCHED_DATA_ROOT} $$.XXXXXXXXXX)
  readonly SCHED_TASK_HOLDER_LOCK=$(mktemp -p ${SCHED_DATA_ROOT} $$.XXXXXXXXXX)
  readonly SCHED_TASK_FINAL_STATUS=$(mktemp -p ${SCHED_DATA_ROOT} $$.XXXXXXXXXX)
  readonly SCHED_TASK_LOG_FOLDER=$(mktemp -p ${SCHED_DATA_ROOT} -d)
  readonly SCHED_CALLER_VARS=$(set | grep '^[a-zA-Z].*=.*' | sed '$a\ \n')
  readonly SCHED_SEPARATOR="@@"
  readonly SCHED_TASK_CODE_RUNNABLE="-127"
  readonly SCHED_TASK_CODE_RUNNING="-1"
  readonly SCHED_TASK_CODE_SUCCEED="0"
  readonly SCHED_TASK_INITIAL_PID="PID_PLACEHOLDER"

  readonly SCHED_CPU_COUNT=$(cat /proc/stat | grep -c cpu[0-9])
  readonly SCHED_DEFAULT_RUNNERS=$((${SCHED_CPU_COUNT} * 2))
  readonly SCHED_MAX_RUNNERS=${SCHED_MAX_RUNNERS:-${SCHED_DEFAULT_RUNNERS}}
  readonly SCHED_ACTIVE_RUNNERS=$(mktemp -p ${SCHED_DATA_ROOT} $$.XXXXXXXXXX)
  readonly SCHED_AVAILABLE_RUNNERS=$(mktemp -p ${SCHED_DATA_ROOT} $$.XXXXXXXXXX)
  if [[ ${SCHED_MAX_RUNNERS} -le 0 ]]; then
    sched::log_fatal "SCHED_MAX_RUNNERS must great than 0"
    exit 1
  fi

  readonly SCHED_DEBUG=${SCHED_DEBUG:-0}
  readonly SCHED_ALLOW_FAILED=${SCHED_ALLOW_FAILED:-0}
  readonly SCHED_TASK_XTRACE_STATE=$(shopt -q -o xtrace; echo $?)

  sched::log_info "Sched startup..."
  sched::log_info "tasks holder at $SCHED_TASK_HOLDER"
  sched_task_id=0
  echo "${SCHED_MAX_RUNNERS}" > "${SCHED_ACTIVE_RUNNERS}"
  echo "${SCHED_MAX_RUNNERS}" > "${SCHED_AVAILABLE_RUNNERS}"
  sched::dispatcher &
  sched_dispatcher_pid=$!
  sched::rover &
  sched_rover_pid=$!
  sched::runner_tuner &
  sched_tuner_pid=$!
}

function sched::shutdown() {
  sched::is_enabled || return 0
  kill -SIGUSR1 ${sched_dispatcher_pid} ${sched_rover_pid} ${sched_tuner_pid} || true
  sched::terminate_running_tasks
  sched::print_pending_tasks
  sched::log_info "Sched shutdown..."
}

function sched::emit() {
  set +x
  local task_cmd=$1
  local task_priority=${2:-0}
  if ! sched::is_enabled || [ ${SCHED_UNSCHED:-0} == 1 ]; then
    eval "sched::open_xtrace && ${task_cmd}"
  else
    if [[ ! ${task_priority} =~ ^-?[0-9]+$ ]]; then
      sched::log_fatal "Task priority must be a number"
      exit 1
    fi
    sched::init_task "${task_cmd}" "$(sched::get_caller_env)" "${task_priority}"
    sched::open_xtrace
  fi
}

function sched::dispatcher() { 
  set +x
  trap 'exit' SIGUSR1
  while true; do
    sleep 0.1
    local task_id=$(sched::pick_task)
    [[ -z "${task_id}" ]] && continue
    local task_cmd="$(sched::get_task_cmd_short "${task_id}")"
    sched::lease_runner "${task_cmd}" || continue
    local task_logfile="$(sched::get_task_logfile "${task_id}")"
    sched::set_task_status "${task_id}" "${SCHED_TASK_CODE_RUNNING}"
    sched::run_task "${task_id}" &
    local task_pid=$!
    sched::set_task_pid "${task_id}" "${task_pid}"
    sched::log_info "Task ${task_id} [ ${task_cmd} ] run with PID ${task_pid} Log ${task_logfile}"
  done
}

function sched::rover() {
  set +x
  trap 'exit' SIGUSR1
  while true; do
    while read task; do
      local task_id=${task%%"${SCHED_SEPARATOR}"*}
      local task_cmd="$(sched::get_task_cmd_short "${task_id}")"
      local task_ret=$(sched::get_task_status "${task_id}")
      case ${task_ret} in
        ""|${SCHED_TASK_CODE_RUNNABLE}|${SCHED_TASK_CODE_RUNNING}) continue ;;
        ${SCHED_TASK_CODE_SUCCEED})
          sched::free_runner "${task_cmd}" || continue
          local task_logfile=$(sched::get_task_logfile "${task_id}")
          sched::log_info "Task ${task_id} succeeded. Log start..."
          cat "${task_logfile}"
          echo
          sched::remove_task "${task_id}"
          ;;
        *)
          sched::free_runner "${task_cmd}" || continue
          local task_logfile=$(sched::get_task_logfile "${task_id}")
          sched::log_fatal "Task ${task_id} [ ${task_cmd} ] failed. Log start..."
          cat "${task_logfile}"
          echo "${task_ret}" > ${SCHED_TASK_FINAL_STATUS}
          sched::remove_task "${task_id}"
      esac
    done <<<"$(cat "${SCHED_TASK_HOLDER}")"
    sleep 1
  done
}

function sched::wait_all_tasks() {
  set +x
  sched::is_enabled || return 0
  local need_exit=${1:-0}
  local last_seek=
  while true; do
    sleep 0.5
    if [[ "${SCHED_ALLOW_FAILED}" == 0  && -s ${SCHED_TASK_FINAL_STATUS} ]]; then
      exit $(cat "${SCHED_TASK_FINAL_STATUS}")
    elif sched::is_tasks_empty; then
      [[ "${need_exit}" == "1" ]] && exit || break
    else
      local tasks=($(sched::get_running_tasks))
      [ "${#tasks[@]}" == 0 ] && continue
      local task_id=${tasks[$((RANDOM % ${#tasks[@]}))]}
      [[ "${task_id}" == "${last_seek}" ]] && continue
      sched::log_infonl "Wait for Task ${task_id} Log $(sched::get_task_logfile "${task_id}")"
      last_seek=${task_id}
    fi
  done
  sched::open_xtrace
}

function sched::wait_all_tasks_and_exit() { sched::wait_all_tasks 1; }

function sched::terminate_running_tasks() {
  sched::is_tasks_empty && return
  for task_id in $(sched::get_running_tasks); do
    local task_pid="$(sched::get_task_pid "${task_id}")"
    kill $(ps -eo pid,ppid | awk "\$2==\"${task_pid}\" {print \$1}") "${task_pid}"
    sched::log_warn "TASK ${task_id} [ $(sched::get_task_cmd_short "${task_id}") ] terminated"
  done
}

function sched::print_pending_tasks() {
  sched::is_tasks_empty && return
  local pending_tasks=
  for task_id in $(sched::get_runnable_tasks); do
    pending_tasks="[ $(sched::get_task_cmd_short "${task_id}") ], ${pending_tasks}"
  done
  [[ -z "${pending_tasks}" ]] && return
  sched::log_warn "Pending tasks: ${pending_tasks}"
}

function sched::log_debug() { [[ "${SCHED_DEBUG}" == "1" ]] && echo -e "\033[K\033[34m[sched-debug] $1\033[0m" || true; }

function sched::log_info() { echo -e "\033[K\033[36m[sched-info] $1\033[0m"; }

function sched::log_infonl() { echo -e -n "\033[K\033[37m[sched-info] $1\033[0m\r"; }

function sched::log_warn() { echo -e "\033[K\033[33m[sched-warn] $1\033[0m"; }

function sched::log_fatal() { echo -e "\033[K\033[31m[sched-fatal] $1\033[0m"; }

function sched::open_xtrace() { [[ "${SCHED_TASK_XTRACE_STATE}" == "0" ]] && set -x || true; }

function sched::close_xtrace() { [[ "${SCHED_TASK_XTRACE_STATE}" == "0" ]] && set +x || true; }

function sched::is_enabled() { [[ "${SCHED_ENABLED}" == "1" ]]; }

function sched::is_tasks_empty() { [[ ! -s ${SCHED_TASK_HOLDER} ]]; }

function sched::lock() { exec 200< "${SCHED_AVAILABLE_RUNNERS}"; flock -w 1 200; }

function sched::unlock() { flock -u 200; }

function sched::lease_runner() {
  local task_cmd=$1
  sched::lock || return 1
  local available_runner_size=$(cat "${SCHED_AVAILABLE_RUNNERS}")
  local active_runner_size=$(cat "${SCHED_ACTIVE_RUNNERS}")
  local leased_runners=$((SCHED_MAX_RUNNERS - available_runner_size))
  if [[ ${available_runner_size} -gt 0 ]] && [[ ${active_runner_size} -gt ${leased_runners} ]]; then
    echo $((available_runner_size - 1)) > "${SCHED_AVAILABLE_RUNNERS}"
    sched::log_debug "Task [ ${task_cmd} ] lease runner successful. Runner [available $((available_runner_size - 1)), active ${active_runner_size}, max ${SCHED_MAX_RUNNERS}]"
    sched::unlock
  else
    sched::log_debug "Task [ ${task_cmd} ] lease runner failed. Runner [available ${available_runner_size}, active ${active_runner_size}, max ${SCHED_MAX_RUNNERS}]"
    sched::unlock
    return 1
  fi
}

function sched::free_runner() {
  local task_cmd=$1
  sched::lock || return 1
  local available_runner_size=$(cat "${SCHED_AVAILABLE_RUNNERS}")
  local active_runner_size=$(cat "${SCHED_ACTIVE_RUNNERS}")
  if [[ ${available_runner_size} -lt ${SCHED_MAX_RUNNERS} ]]; then
    echo $((available_runner_size + 1 )) > "${SCHED_AVAILABLE_RUNNERS}"
    sched::log_debug "Task [ ${task_cmd} ] free runner successful. Runner [available $((available_runner_size + 1)), active ${active_runner_size}, max ${SCHED_MAX_RUNNERS}]"
    sched::unlock
  else
    sched::log_debug "Task [ ${task_cmd} ] free runner failed. Runner [available ${available_runner_size}, active ${active_runner_size}, max ${SCHED_MAX_RUNNERS}]"
    sched::unlock
    return 1
  fi
}

function sched::runner_tuner() {
  set +x
  trap 'exit' SIGUSR1
  # proportional gain control
  local gain=0.8
  local target_load=1.5

  local num_runner_raw=1
  local num_runners=${NUM_RUNNERS_RAW}

  while true; do
    local load_factor=$(awk -v x=$(cut -d " " -f 1 /proc/loadavg) -v y=${SCHED_CPU_COUNT} 'BEGIN{printf "%.2f", x/y}')
    local adjust=$(awk -v x=${target_load} -v y=${load_factor} -v z=${gain} 'BEGIN{printf "%.2f", (x-y)*z}')

    local new_runners_raw=$(awk -v x=${num_runner_raw} -v y=${adjust} 'BEGIN{printf "%.2f", x + y}')
    local new_runners=$(printf "%.f" ${new_runners_raw})

    if [[ ${new_runners} -lt 1 ]]; then
      num_runners=1
    elif [[ ${new_runners} -gt ${SCHED_MAX_RUNNERS} ]]; then
      num_runners=${SCHED_MAX_RUNNERS}
    else
      num_runners=${new_runners}
      num_runner_raw=${new_runners_raw}
    fi  

    sched::lock || continue
    local active_runners=$(cat "${SCHED_ACTIVE_RUNNERS}")
    if [[ ${active_runners} -ne ${num_runners} ]]; then
      echo ${num_runners} > "${SCHED_ACTIVE_RUNNERS}"
      sched::log_debug "Runner tuned [previous ${active_runners}, current ${num_runners}]"
    fi
    sched::unlock
    sleep 3
  done
}

function sched::init_task() {
  local task_cmd=$1
  local task_env=$2
  local task_priority=$3
  local task_id=$((++sched_task_id))
  until flock -s "${SCHED_TASK_HOLDER_LOCK}" grep -q "^${task_id}${SCHED_SEPARATOR}" "${SCHED_TASK_HOLDER}"; do
    flock "${SCHED_TASK_HOLDER_LOCK}" echo "${task_id}${SCHED_SEPARATOR}${task_cmd}${SCHED_SEPARATOR}${SCHED_TASK_CODE_RUNNABLE}${SCHED_SEPARATOR}${SCHED_TASK_INITIAL_PID}${SCHED_SEPARATOR}${SCHED_TASK_LOG_FOLDER}/$RANDOM$RANDOM.log${SCHED_SEPARATOR}${task_env}${SCHED_SEPARATOR}${task_priority}" >> "${SCHED_TASK_HOLDER}"
  done
}

function sched::remove_task() {
  local task_id=$1
  until ! flock -s "${SCHED_TASK_HOLDER_LOCK}" grep -q "^${task_id}${SCHED_SEPARATOR}" "${SCHED_TASK_HOLDER}"; do
    flock "${SCHED_TASK_HOLDER_LOCK}" sed -i "/^"${task_id}${SCHED_SEPARATOR}"/d" ${SCHED_TASK_HOLDER}
  done
}

function sched::run_task() {
  local task_id=$1
  local task_cmd=$(sched::get_task_cmd "${task_id}")
  local task_logfile=$(sched::get_task_logfile "${task_id}")
  trap '(sched::set_task_status "${task_id}" $?) 2>/dev/null' EXIT
  eval export $(sched::get_task_env "${task_id}") IFS=\"$' \t\n'\"
  eval "sched::open_xtrace && ${task_cmd}" &> "${task_logfile}"
  exit $?
}

function sched::get_task_cmd() {
  local task_id=$1
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$1==\"${task_id}\" {print \$2}" "${SCHED_TASK_HOLDER}"
}

function sched::get_task_cmd_short() {
  local task_id=$1
  sched::get_task_cmd "$task_id" | awk '{print $1}'
}

function sched::set_task_status() {
  local task_id=$1
  local task_status=$2
  until [[ "$(sched::get_task_status "${task_id}")" == "${task_status}" ]]; do
    flock "${SCHED_TASK_HOLDER_LOCK}" sed -i -r "/^"${task_id}${SCHED_SEPARATOR}"/s#${SCHED_SEPARATOR}-?[[:digit:]]+#${SCHED_SEPARATOR}${task_status}#" "${SCHED_TASK_HOLDER}" 2>/dev/null
  done
}

function sched::get_task_status() {
  local task_id=$1
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$1==\"${task_id}\" {print \$3}" "${SCHED_TASK_HOLDER}"
}

function sched::set_task_pid() {
  local task_id=$1
  local task_pid=$2
  until [[ "$(sched::get_task_pid "${task_id}")" == "${task_pid}" ]]; do
    flock "${SCHED_TASK_HOLDER_LOCK}" sed -i -r "/^"${task_id}${SCHED_SEPARATOR}"/s#${SCHED_SEPARATOR}${SCHED_TASK_INITIAL_PID}#${SCHED_SEPARATOR}${task_pid}#" "${SCHED_TASK_HOLDER}" 2>/dev/null
  done
}

function sched::get_task_pid() {
  local task_id=$1
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$1==\"${task_id}\" {print \$4}" "${SCHED_TASK_HOLDER}"
}

function sched::get_task_logfile() {
  local task_id=$1
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$1==\"${task_id}\" {print \$5}" "${SCHED_TASK_HOLDER}"
}

function sched::get_task_env() {
  local task_id=$1
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$1==\"${task_id}\" {print \$6}" "${SCHED_TASK_HOLDER}"
}

function sched::get_caller_env() {
  local sched_caller_env=
  local env_tmp=$(echo "${SCHED_CALLER_VARS}$(set | grep '^[a-zA-Z].*=.*')" | sort | uniq -u  | grep -v "=$'" | grep -v -E '^(sched_|SCHED_|CI_|PIPESTATUS|BASH|SHELL|FUNCNAME).*$')
  while IFS=$'\n' read -r env; do
    local same_env=false
    for var in ${SCHED_CALLER_VARS}; do
      [ "$env" == "$var" ] && same_env=true && break
    done
    $same_env || sched_caller_env+=" $env "
  done <<<"$env_tmp"
  echo "$sched_caller_env"
}

function sched::pick_task() {
  sched::get_priority_runnable_tasks 1 | awk '{print $1}'
}

function sched::get_priority_runnable_tasks() {
  local select_priority=${1:-0}
  if [ ${select_priority} == 0 ]; then
    flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$3==${SCHED_TASK_CODE_RUNNABLE} {print \$1,\$7}" "${SCHED_TASK_HOLDER}" | sort -rnk2 | awk '{print $1}' | sed ':a;N;$!ba;s/\n/ /g'
  else
    flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$3==${SCHED_TASK_CODE_RUNNABLE} {print \$1,\$7}" "${SCHED_TASK_HOLDER}" | sort -rnk2 | awk 'NR==1 || arr[1]==$2 {arr[NR]=$2; print $1 | "sort -n"}' | sed ':a;N;$!ba;s/\n/ /g'
  fi
}

function sched::get_runnable_tasks() {
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$3==${SCHED_TASK_CODE_RUNNABLE} {print \$1}" "${SCHED_TASK_HOLDER}" | sed ':a;N;$!ba;s/\n/ /g'
}

function sched::get_running_tasks() {
  flock -s "${SCHED_TASK_HOLDER_LOCK}" awk -F "${SCHED_SEPARATOR}" "\$3==${SCHED_TASK_CODE_RUNNING} {print \$1}" "${SCHED_TASK_HOLDER}" | sed ':a;N;$!ba;s/\n/ /g'
}

declare -A KIND_NODE_VERMAP
KIND_NODE_VERMAP=(
    [v0.19.0]=v1.26.2
    [v0.27.0]=v1.32.2
)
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

#!/bin/bash
MISLABELED_ARM64_IMAGES=()

#!/bin/bash
CHECK_MULTI_ARCH_IMAGES=()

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

#!/bin/bash

function kubean::install(){
       local kubeanVersion=$1
       local localRegistry=$2
       local chartRepo=${3:-""}
       local miniReplicas=${4-"false"}
       local chartRepoAuth=${5:-""}

       if ! common::getComponentEnable "kubean" && [ "$currentStep" == 7 ]; then
         log_warn "*** Skip install/upgrade kubean as it is disabled ***"
         return
       fi

       echo "Install kuBean $kubeanVersion"

       if [[ $(helm list -A  | grep deployed  | grep kubean | grep "$kubeanVersion" || echo "") =~ "kubean" ]] ; then
         echo "charts kubean ${kubeanVersion} has been deployed"
       else

         local regFlag=" --set kubeanOperator.image.registry=ghcr.io --set kubeanAdmission.image.registry=ghcr.io \
                          --set sprayJob.image.registry=ghcr.io"
         if [ -n "$localRegistry" ];then
              regFlag=" --set kubeanOperator.image.registry=${localRegistry}/ghcr.io --set kubeanAdmission.image.registry=${localRegistry}/ghcr.io \
                          --set sprayJob.image.registry=${localRegistry}/ghcr.io"
         fi
         local replicaParam=" --set kubeanOperator.replicaCount=3 --set kubeanAdmission.replicaCount=3 "
         if [ "$miniReplicas" == "true" ] || [ "$MasterNodeHA" == "false" ];then
              replicaParam=" --set kubeanOperator.replicaCount=1 --set kubeanAdmission.replicaCount=1 "
         fi
         local keypairParam=""
         if [ -s "$INSTALL_DATA_PATH/keys/private_key.pem" ]; then
           keypairParam+=" --set kubeanOperator.crypto.skBase64=$(base64 -w0 $INSTALL_DATA_PATH/keys/private_key.pem) "
         fi
         if [ -s "$INSTALL_DATA_PATH/keys/public_key.pem" ]; then
           keypairParam+=" --set kubeanOperator.crypto.pkBase64=$(base64 -w0 $INSTALL_DATA_PATH/keys/public_key.pem) "
         fi
         flags="$regFlag $replicaParam $keypairParam --set kubeanOperator.operationsBackendLimit=20 "
         # The shared Helm wrapper requires a values file. Keep this
         # Kubernetes-only build independent from chart_values.sh, which also
         # contains DCE component-specific migrations that are not needed for
         # kubean.
         local values_file
         values_file=$(mktemp -p "${TMP_ROOT:-/tmp}" kubean-values.XXXXXX.yaml)
         echo '{}' > "$values_file"
         if [ "$OfflineFolder" == "" ]; then
           misc::exec_with_retry helm repo add kubean-io "${chartRepo:-"https://kubean-io.github.io/kubean-helm-chart/"}" --force-update ${chartRepoAuth}
           misc::exec_with_retry helm repo update kubean-io
           misc::exec_with_retry helm upgrade --install --create-namespace --cleanup-on-fail kubean -n kubean-system kubean-io/kubean --wait --timeout 10m0s --version="$kubeanVersion" -f "$values_file" $flags
         else
           misc::check_chart_tgz_file "${OfflineFolder}/kubean/kubean*.tgz" "${kubeanVersion}"
           common::exec_hidden_output helm upgrade --install --create-namespace --cleanup-on-fail kubean -n kubean-system "${OfflineFolder}/kubean/kubean-${kubeanVersion}.tgz" --version="$kubeanVersion" -f "$values_file" $flags --wait --timeout 10m0s
         fi

         # Restart kubean deployments to ensure pods are refreshed after upgrade
         echo "Restarting kubean deployments..."
         kubectl rollout restart deployment kubean -n kubean-system 2>/dev/null || true
         kubectl rollout restart deployment kubean-admission -n kubean-system 2>/dev/null || true
         kubectl rollout status deployment kubean -n kubean-system --timeout=5m0s 2>/dev/null || true
         kubectl rollout status deployment kubean-admission -n kubean-system --timeout=5m0s 2>/dev/null || true

       fi
       misc::timing::elapse
}

function kubean::check_target_k8s_version_file_available() {
  local binary_http_service_mode=$1
  local binary_http_service_addr=$2 ## $BinaryRepository
  local k8s_version=$3
  if [ "$binary_http_service_mode" != "builtin" ] && [ "$binary_http_service_mode" != "external" ] ; then

    return ## online, no check, available
  fi
  if curl --output /dev/null --silent --head --fail $binary_http_service_addr/dl.k8s.io/release/$k8s_version/bin/linux/arm64/kubectl || curl --output /dev/null --silent --head --fail $binary_http_service_addr/dl.k8s.io/release/$k8s_version/bin/linux/amd64/kubectl ; then
    echo "check $k8s_version file in $binary_http_service_addr/dl.k8s.io successfully"
    return ## available
  fi
  echo "can not find $k8s_version kubectl file in $binary_http_service_addr/dl.k8s.io and exit"
  exit 1
}

function kubean::check_target_k8s_version_image_available() {
  local image_service_mode=$1
  local image_registry_host=$2
  local k8s_version=$3
  local image_registry_username=$4
  local image_registry_pass=$5

  if [ "$image_service_mode" != "builtin" ] && [ "$image_service_mode" != "external" ] ; then
    return ## online, no check, available
  fi
  local args=""
  if [ -n "$image_registry_username" ] ; then
    args=" --username $image_registry_username  --password $image_registry_pass "
  fi
  if skopeo inspect --insecure-policy --tls-verify=false $args docker://$image_registry_host/registry.k8s.io/kube-apiserver:$k8s_version 2>&1> /dev/null || skopeo inspect --insecure-policy --tls-verify=false $args docker://$image_registry_host/kube-apiserver:$k8s_version 2>&1> /dev/null ; then
    echo "check $k8s_version kube-apiserver image in $image_registry_host successfully"
    return ## available
  fi
  echo "can not check $k8s_version kube-apiserver image in $image_registry_host and exit"
  exit 1
}

#---------------------
# 辅助函数, 拍下KuBean的CRD，然后等待结束
#-------------------
function kubean::runKuBeanOps(){
      local myClusterName=$1
      local kuBeanCRD=${2-$CLUSTER_MGMT_CRD}
      local new_k8s_version=$3
      local opsName=${myClusterName}-ops
      local varsConf=${myClusterName}-vars-conf
      # 为了重入，检查之前已存在的Ops CR
      local previous_status=$(kubectl get clusteroperations.kubean.io/${opsName} -o=jsonpath='{.status.status}' 2>/dev/null)
      local previous_ops_action=$(kubectl get clusteroperations.kubean.io/${opsName} -o=jsonpath='{.spec.action}' 2>/dev/null) ## cluster.yml or upgrade-cluster.yml or reset.yml
      local previous_k8s_version=$(kubectl get cm $varsConf -n kubean-system -o=jsonpath='{.data}' | grep -E -o "kube_version:\s?[vV0-9.]+" | awk '{print $2}' 2>/dev/null || echo "") # v1.24.5
      if [ "$previous_status" == "Running" ] || [ "$previous_status" == "Failed" ]; then
          echo "Warning: Previous KubeanOps CRD exiting and still in state of $previous_status, will remove it !!"
          kubectl delete clusteroperations.kubean.io/${opsName}
          sleep 10
      fi

      if [ "$previous_status" == "Succeeded" ] && [ "$previous_ops_action" == "reset.yml" ] ; then
          ## remove the finished reset job , for re-run it
          echo "Warning: Previous Reset KubeanOps CRD exiting and in state of $previous_status, will remove it !!"
          kubectl delete clusteroperations.kubean.io/${opsName}
          sleep 10
      fi

      if [ "$previous_status" == "Succeeded" ] &&  misc::is_on_upgrade  && [ "$previous_ops_action" == "upgrade-cluster.yml" ] ;then
          echo "Warning: Previous upgrade-cluster.yml KuBeanOps was successful, skip for this time. If you would like to re-run, please delete the KuBeanOps CR."
          return
      fi

      if [ "$previous_status" == "Succeeded" ] &&  (! misc::is_on_upgrade)  && [ "$previous_ops_action" == "cluster.yml" ] ;then
          echo "Warning: Previous cluster.yml KuBeanOps was successful, skip for this time. If you would like to re-run, please delete the KuBeanOps CR."
          return
      fi

      if ( [ "$previous_status" == "Succeeded" ] && [ "${previous_k8s_version#v}" == "${new_k8s_version#v}" ] ) && ( [ "$previous_ops_action" == "upgrade-cluster.yml" ] || [ "$previous_ops_action" == "cluster.yml" ] ); then
        echo "kubean::runKuBeanOps new K8S Version:$new_k8s_version and it is already installed , and skip install/upgrade."
        return
      fi

      kubectl delete clusteroperations.kubean.io/${opsName} || true
      sleep 3

      # 拍下Kubean CR
      # Remove trailing spaces to ensure that the yaml format is properly nested in hosts-conf and vars-conf
      sed -i 's/ *$//' "$kuBeanCRD"
      kubectl apply -f $kuBeanCRD
      # 等待Cluster CR
      echo "$(date)"
      while true;do
            local status=$(kubectl get clusteroperations.kubean.io/${opsName} -o=jsonpath='{.status.status}')
            local runningPods=$(kubectl -n kubean-system get po |grep kubean-${opsName}-job |grep Running| wc -l)
            if ([ "$status" == "Running" ] && [ $runningPods -gt 0 ]) || [ "$status" == "Failed" ] || [ "$status" == "Succeeded" ] ;then
                  echo "kubeanOps status = $status"
                  break;
            else
                  echo "waiting kubean job to be running.."
            fi
            sleep 10;
      done
      #后台打印日志
      echo "========= Log of kubean =============="
      kubectl  -n kubean-system logs -f job/kubean-${opsName}-job --tail 10 &
      LOG_PID=$(echo $!)
      sleep 3
      # 等job结束杀死打印进程
      while true;do
            status=$(kubectl get clusteroperations.kubean.io/${opsName} -o=jsonpath='{.status.status}')
            if [ "$status" != "Running" ]  ;then
                  echo "Job completed. status = $status"
                  # Use TEST EXPRESSION instead, "ps" would traverse all processes's speficied files
                  # which may be blocked by some processes
                  if [ -d "/proc/$LOG_PID" ]; then
                     echo "killing log printing"
                     kill -9 $LOG_PID
                  fi
                  break;
            fi
            sleep 10;
      done
      jobstatus=$(kubectl get clusteroperations.kubean.io/${opsName} -o=jsonpath='{.status.status}')
      if [ "$jobstatus" == "Failed" ]; then
          echo "KuBean Failed!"
          exit 3
      else
          echo "KuBean Completed!"
      fi
      echo "$(date)"
      misc::timing::elapse
}


#--------------------------
# 帮助函数, 获取新集群的kube.Conf,然后设为环境变量KUBECONFIG
#--------------------------
function kubean::switchToK8sContext(){
    local myClusterName=$1
    local TmpDir=$2 # use a separate kubeconfig directory for each run
    if [ "$TmpDir" == "" ] || [ "$myClusterName" == "" ]; then
      echo "[Error] Invalid Argument for kubean::switchToK8sContext,Abort"
      exit 1
    fi

    #获取集群的状态
    #echo "[DEBUG]: Currently use context $(kubectl config current-context),ENV KUBECONFIG=$KUBECONFIG"
    local kubeConfFile=${TmpDir}/${myClusterName}-kube.conf
    if [ "$(kubectl --kubeconfig ~/.kube/config config current-context)" == "$myClusterName-admin@$myClusterName" ] && kubectl --kubeconfig ~/.kube/config cluster-info &> /dev/null; then
      kubeConfFile=~/.kube/config
    fi
    if [ -f ${kubeConfFile} ]; then
        echo "[DEBUG]: kubeConfFile $kubeConfFile already exist. Just use it! "
    else
        #echo "[Warning]: Precondition: current context should be parent kubean context !"
        echo "Generating the kube.conf for $myClusterName ..."
        # kubean返回的kube.conf
        local cmName=$(kubectl -n kubean-system get clusters.kubean.io ${myClusterName} -ojsonpath='{.spec.kubeconfRef.name}')
        if [ "$cmName" == "" ];then
                echo "[Error] Failed to obtain kube.conf from Cluster CRD ${myClusterName}"
                return 1
        fi
        #将Configmap里的JSON格式的kubeconfig变为文件
        kubectl -n kubean-system get cm $cmName  -ojsonpath='{.data}' > $kubeConfFile
        sed -i 's/\\n/\n/g' $kubeConfFile
        sed -i 's/{"config":"//g'  $kubeConfFile
        sed -i 's/"}//g' $kubeConfFile
        sed -i "s/cluster.local/$myClusterName/g" $kubeConfFile
        sed -i "s/kubernetes-admin/$myClusterName-admin/g" $kubeConfFile
        chmod go-r $kubeConfFile
    fi
    #默认kube.Conf指定集群
    export KUBECONFIG=$kubeConfFile
    echo "Inspect Cluster with new Context...(KUBECONFIG=$kubeConfFile)"
    echo "----------------------"
    echo "$(kubectl get no)"
    echo "----------------------"

}

#-------------------
# 迁移 ： 保存KuBean配置
#--------------------
function kubean::migrate() {
      local kind_kubconf=$1
      local new_cluster_name=$2
      local context_folder=$3
      common::getComponentEnable "kubean" || return 0
      if [ "$kind_kubconf" == "" ] || [ "$new_cluster_name" == "" ] || [ "$context_folder" == "" ];then
             echo "[Error] Invalid parameter for kubean::migrate(). Abort"
             exit 2
      fi
      #################
      # 保存KuBean配置
      ################
      #"暂时保存KuBean配置，准备未来迁移KuBean的配置到新的集群里"
      echo "Staging the Kubean configuration, which will be migrate to new cluster later..."
      local tempKubeanCF=$(mktemp -p "${TMP_ROOT}")
      # 切换上下文到kind集群
      kind::switch_to_kind_kube_conf "$kind_kubconf"
      kubectl  -n kubean-system get cm ${new_cluster_name}-hosts-conf -o yaml | yq 'del( .metadata.uid )' | yq 'del( .metadata.resourceVersion )' | yq 'del(.metadata.creationTimestamp)' > $tempKubeanCF
      echo "---" >> $tempKubeanCF
      kubectl  -n kubean-system get cm ${new_cluster_name}-kubeconf   -o yaml | yq 'del( .metadata.uid )' | yq 'del( .metadata.resourceVersion )' | yq 'del(.metadata.creationTimestamp)' >> $tempKubeanCF
      echo "---" >> $tempKubeanCF
      kubectl  -n kubean-system get cm ${new_cluster_name}-vars-conf  -o yaml | yq 'del( .metadata.uid )' | yq 'del( .metadata.resourceVersion )' | yq 'del(.metadata.creationTimestamp)' >> $tempKubeanCF
      local tempCR=$(mktemp -p "${TMP_ROOT}")
      kubectl get clusters.kubean.io ${new_cluster_name} -o yaml | \
              yq 'del( .metadata.uid )' | \
              yq 'del( .metadata.resourceVersion )'| \
              yq 'del(.metadata.creationTimestamp)' | \
              yq 'del(.metadata.managedFields)' | \
              yq 'del(.status)'| \
              yq 'del(.spec.phase)'| \
              yq 'del( .spec.condtions)'| \
              yq 'del(.spec.condition)' > $tempCR
      echo "---"     >> $tempKubeanCF
      cat ${tempCR}  >> $tempKubeanCF
      #切换上下文到目标集群
      kubean::switchToK8sContext "$new_cluster_name" "$context_folder"
       #"迁移KuBean的配置到新的集群里"
       echo "Migrating the Kubean configuration to newly created management cluster..."
       if [ -f $tempKubeanCF ];then
          set +e ## FIXME
          kubectl -n kubean-system apply -f $tempKubeanCF 2>&1>/dev/null
          set -e
       else
          echo "Error: Kubean dump file $tempKubeanCF not found.."
       fi
}

function kubean::check_cluster_status(){
  local node_not_ready_count=0
  local unhealthy_system_pods=""

  kubectl cluster-info
  if [[ $? -ne 0 ]]; then
    log_erro "cluster status check failed"
  fi
  # the for loop runs for a maximum of 5 minutes(300s)
  for try in {1..30} ; do
    node_not_ready_count=$(kubectl get node | grep NotReady | wc -l)
    if [ "$node_not_ready_count" -eq "0" ]; then
      break
    fi
    kubectl get node -o wide --no-headers | grep NotReady | while read -r line; do
      log_warn "${line}"
    done
    sleep 10
  done
  if [ "$node_not_ready_count" -ne "0" ]; then
    log_erro "Global cluster has non-ready nodes."
  fi

  # Wait for system Deployments and fail explicitly on image/container errors.
  # This prevents a cluster with missing offline images from being reported as
  # successfully installed merely because all Nodes are Ready.
  kubectl wait --for=condition=Available deployment --all -A --timeout=300s || true
  for try in {1..30}; do
    unhealthy_system_pods=$(kubectl get pods -A --no-headers 2>/dev/null | \
      awk '$4 ~ /^(ImagePullBackOff|ErrImagePull|CrashLoopBackOff|CreateContainerConfigError|CreateContainerError|Error)$/ {print}')
    [ -z "$unhealthy_system_pods" ] && break
    echo "$unhealthy_system_pods" | while read -r line; do log_warn "$line"; done
    sleep 10
  done
  if [ -n "$unhealthy_system_pods" ]; then
    echo "$unhealthy_system_pods"
    log_erro "Global cluster has unhealthy system pods. Check the offline image bundle and registry."
  fi
  log_info "The overall status of the global cluster is ok."
}

function kubean::create_update_kubeconf_task() {
  local cluster_name=${1:-"my-cluster"}
  local task_type=${2:-"cronjob"}
  local sprayjob_image_repo=$(helm get values kubean -n kubean-system | yq '.sprayJob.image.registry')

  kubectl apply -f "$KubeanConfFile" -l kubean.io/action=update-kubeconf
  local template="
          serviceAccountName: kubean
          containers:
          - name: update-kubeconf
            image: $sprayjob_image_repo/kubean-io/spray-job:$KUBEAN_VER
            imagePullPolicy: IfNotPresent
            command:
            - /bin/update-kubeconf
            volumeMounts:
            - mountPath: /bin/update-kubeconf
              name: update-kubeconf
              readOnly: true
              subPath: update-kubeconf
          volumes:
          - configMap:
              defaultMode: 0700
              name: update-kubeconf
            name: update-kubeconf
          restartPolicy: \$restart_policy
"
  if [ "$task_type" == "cronjob" ]; then
    template=$(echo "$template" | sed "s@\$restart_policy@OnFailure@")
    kubectl apply -f - <<EOF  
apiVersion: batch/v1
kind: CronJob
metadata:
  name: $cluster_name-update-kubeconf
  namespace: kubean-system
spec:
  schedule: "@monthly"
  successfulJobsHistoryLimit: 5
  failedJobsHistoryLimit: 10
  jobTemplate:
    spec:
      template:
        spec:
          $template
EOF
  elif [ "$task_type" == "job" ]; then
    local job_name=$cluster_name-update-kubeconf-$(head /dev/urandom | sha256sum | cut -c 1-7)
    template=$(echo "$template" | sed "s@\$restart_policy@Never@")
    kubectl apply -f - <<EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: $job_name
  namespace: kubean-system
spec:
  ttlSecondsAfterFinished: 100
  backoffLimit: 0
  template:
    spec:
      $template
EOF
    kubectl wait --for jsonpath='{.status.ready}'=1 jobs/$job_name -n kubean-system --timeout=10m
    timeout 10m kubectl logs -f job/$job_name -n kubean-system --pod-running-timeout=1m
    if [ $? -ne 0 ] || [ "$(kubectl get job/$job_name -n kubean-system -ojsonpath='{.status.failed}')" == 1 ]; then
      log_erro "Failed to update kubeconfig"
    fi
  fi
}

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

#!/bin/bash

# Copyright 2023 Authors of kubean-io
# SPDX-License-Identifier: Apache-2.0

set -e

MINIO_USER=${MINIO_USER:-""}
MINIO_PASS=${MINIO_PASS:-""}

function iso::add_mc_host_conf() {
  local minio_addr=$1
  local minio_user=$2
  local minio_pass=$3
  if [ -z "${minio_user}" ]; then
    echo "need MINIO_USER and MINIO_PASS"
    exit 1
  fi
  if ! mc alias set kubeaniominioserver "${minio_addr}" "${minio_user}" "${minio_pass}"; then
    echo "mc add ${minio_addr} server failed"
    exit 1
  fi
}

function iso::del_mc_host_conf() {
  echo "remove mc config"
  local iso_parallel_lock=$1
  flock ${iso_parallel_lock} mc alias remove kubeaniominioserver || true
}

function iso::check_mc_cmd() {
  if which mc; then
    echo "mc check successfully"
  else
    echo "please install mc first"
    exit 1
  fi
}

function iso::ensure_kubean_bucket() {
  if ! mc ls kubeaniominioserver/kubean >/dev/null 2>&1; then
    echo "create bucket 'kubean'"
    mc mb -p kubeaniominioserver/kubean
    mc anonymous set download kubeaniominioserver/kubean
  fi
}

function iso::mk_server_path() {
  local iso_mnt_path=$1 
  for path in $(find $iso_mnt_path); do
    if [ -L "$path" ]; then
      if echo "$path" | grep 'ubuntu' &>/dev/null; then
        echo "/ubuntu-iso"
        return
      fi
    fi
    if [ -f "$path" ]; then

      if [[ "$(basename $path)" = ".productinfo" ]]; then
        # release V10（SP2）/(Sword)-aarch64-Build09/20210524
        if grep -q "SP2" $path; then
          if grep -q "aarch64" $path; then
            echo "/kylin-iso/10/sp2/os/aarch64"
            return
          else
            echo "/kylin-iso/10/sp2/os/x86_64"
            return
          fi
        # release V10 SP3 2403/(Halberd)-aarch64-Build20/20240426
        elif grep -q "SP3" $path; then
          if grep -q "aarch64" $path; then
            echo "/kylin-iso/10/sp3/os/aarch64"
            return
          else
            echo "/kylin-iso/10/sp3/os/x86_64"
            return
          fi
        # release V11 2503/(Swan25)-aarch64-build20/20250715
        elif grep -q "V11 2503" $path; then
          if grep -q "aarch64" $path; then
            echo "/kylin-iso/11/2503/os/aarch64"
            return
          else
            echo "/kylin-iso/11/2503/os/x86_64"
            return
          fi
        fi
      fi
      if [ "$(basename $path)" = ".treeinfo" ]; then
        local arch=$(sed -n '/^\[general\]/,$p' $path | sed -n 's/arch = //p' | head -1)
        local os=$(sed -n '/^\[general\]/,$p' $path | sed -n 's/name = //p' | head -1)
        local version=$(sed -n '/^\[general\]/,$p' $path | sed -n 's/version = //p' | head -1 | cut -d. -f1)

        if [[ "$os" =~ "openEuler" ]]; then
          local euler_version=$(sed -n '/^\[general\]/,$p' $path | sed -n 's/version = //p' | head -1  | sed -e 's/LTS//g' | sed -e 's/SP[0-9]//g' | sed -e 's/sp[0-9]//g'  |  tr -d '-') ## 22.03LTS => 22.03 , 22.03LTS SP1 => 22.03
          echo "/openeuler-iso/$euler_version/os/$arch"
          return
        fi

        if [[ "$os" =~ "CentOS" ]]; then
          echo "/centos-iso/$version/os/$arch"
          return
        fi
        if [[ "$os" =~ "Red Hat" ]]; then
          # set var releasever to '7Server' when OS is RHEL 7.x 
          if [[ "$version" == "7" ]]; then
            echo "/redhat-iso/7Server/os/$arch"
            return
          fi
          echo "/redhat-iso/$version/os/$arch"
          return
        fi
        if [[ "$os" =~ "UnionTechOS" ]]; then
          echo "/uos-iso/$version/os/$arch"
          return
        fi
        if [[ "$os" =~ "Oracle Linux" ]]; then
          echo "/oracle-iso/$version/os/$arch"
          return
        fi
        if [[ "$os" =~ "TencentOS" ]]; then
          if [ "${version}" == "8" ] || [ "${version}" == "3" ]; then
            echo "/tencent-iso/3/os/$arch"
            return
          fi
        fi
        if [[ "$os" =~ "BigCloud" ]]; then
          if [[ "${version}" == "21" ]]; then
            echo "/bigcloud-iso/2110/os/$arch"
            return
          fi
        fi
        if [[ "$os" =~ "Rocky Linux" ]]; then
          echo "/rocky-iso/$version/os/$arch"
          return
        fi
      fi
    fi
  done
  echo ""
  return
}

function iso::mount_file() {
  local iso_file_path=$1
  local iso_mnt_path=$2
  if [ -z "${iso_file_path}" ]; then
    echo "empty ISO IMAGE PATH"
    exit 1
  fi

  mkdir -p ${iso_mnt_path}

  if ls ${iso_mnt_path} | grep -i -E "EFI|images|isolinux|LiveOS|Packages|repodata|boot|dists|live|pool" >/dev/null 2>&1 ; then
    ## try to umount.
    echo "try to umount ${iso_mnt_path} first"
    iso::unmount_file "${iso_mnt_path}" || true
  fi

  echo "mount ISO file"
  if ! mount -o loop,ro "${iso_file_path}" ${iso_mnt_path}; then
    echo "mount ${iso_file_path} failed"
    exit 1
  fi
}

function iso::unmount_file() {
  local iso_mnt_path=$1
  echo "unmount ISO file"
  umount ${iso_mnt_path} || true
}

function iso::import_data() {
  local iso_file_path=$1
  local iso_mnt_path=$2
  local is_cp_path=$3
  local target_path=$4
  
  if [ "${is_cp_path}" == "false" ]; then
    echo "start push ISO data into minio"
  else
    echo "start copy ISO data into ${target_path}"
  fi
  local minio_server_path=$(iso::mk_server_path "${iso_mnt_path}")

  if [ -z "${minio_server_path}" ]; then
    echo "can not find os version and arch info from ${iso_file_path}"
    exit 1
  fi
  local minio_files_path="kubeaniominioserver/kubean${minio_server_path}"
  local path_list=()

  if [ -d "${iso_mnt_path}/Packages" ]; then
    path_list+=("${iso_mnt_path}/Packages")
  fi

  if [ -d "${iso_mnt_path}/repodata" ]; then
    path_list+=("${iso_mnt_path}/repodata")
  fi

  if [ -d "${iso_mnt_path}/BaseOS" ]; then
    path_list+=("${iso_mnt_path}/BaseOS")
  fi
  if [ -d "${iso_mnt_path}/AppStream" ]; then
    path_list+=("${iso_mnt_path}/AppStream")
  fi

  if [ -d "${iso_mnt_path}/dists" ]; then
    path_list+=("${iso_mnt_path}/dists")
  fi
  if [ -d "${iso_mnt_path}/pool" ]; then
    path_list+=("${iso_mnt_path}/pool")
  fi
  if [ -d "${iso_mnt_path}/minimal" ]; then
    path_list+=("${iso_mnt_path}/minimal")
  fi 
  if [ -d "${iso_mnt_path}/Minimal" ]; then
    path_list+=("${iso_mnt_path}/Minimal")
  fi 
  
  if [ "${#path_list[@]}" -le 0 ]; then
    echo "cannot find valid repo data from ${iso_file_path}"
    exit 1
  fi

  for path_name in "${path_list[@]}"; do
    if [ "${is_cp_path}" == "true" ]; then
      mkdir -p "${target_path}/${minio_server_path}"
      cp -vr "${path_name}" "${target_path}/${minio_server_path}"
    else
      ## "/mnt/kubean-temp-iso/Pkgs" => "kubeaniominioserver/kubean/centos-dvd/7/os/x86_64/"
      stderr=$(mc cp --quiet --no-color --recursive "${path_name}" "${minio_files_path}" 2>&1 > /dev/null)
      if [[ -n "${stderr}" ]]; then
        echo "error: ${stderr}"
        exit 1
      fi

      if [ "${path_name}" == "${iso_mnt_path}/dists" ]; then
        mc rm --no-color ${minio_files_path}/dists/$(dir --hide=*stable ${path_name})/Release ${minio_files_path}/dists/$(dir --hide=*stable ${path_name})/Release.gpg
      fi
    fi
  done
}

function iso::import_main() {
  local minio_api_addr=${1:-'http://127.0.0.1:9000'}
  local iso_file_path=${2}
  local iso_mnt_path=${3:-"${TMP_ROOT:-/var/lib/k8s-install/tmp}/kubean-temp-iso"}

  local is_cp_path=false
  local target_path="${minio_api_addr}"
  local iso_parallel_lock="/var/lock/kubean-import.lock"

  if [[ "${target_path}" != "https://"* ]] && [[ "${target_path}" != "http://"* ]] ; then
    is_cp_path=true
    mkdir -p "${target_path}"
  fi

  start=$(date +%s)

  if [[ "${is_cp_path}" == "false" ]]; then
    iso::check_mc_cmd
    iso::add_mc_host_conf "${minio_api_addr}" "${MINIO_USER}" "${MINIO_PASS}"
    iso::ensure_kubean_bucket
  fi
  iso::mount_file "${iso_file_path}" "${iso_mnt_path}"
  export -f iso::import_data iso::mk_server_path
  local import_status=0
  set +e
  flock -s ${iso_parallel_lock} bash -c "iso::import_data '${iso_file_path}' '${iso_mnt_path}' '${is_cp_path}' '${target_path}'"
  import_status=$?
  set -e
  iso::unmount_file "${iso_mnt_path}"
  rmdir "${iso_mnt_path}" 2>/dev/null || true
  if [[ "${is_cp_path}" == "false" ]]; then
    iso::del_mc_host_conf "${iso_parallel_lock}"
  fi
  if [ "$import_status" -ne 0 ]; then
    return "$import_status"
  fi

  end=$(date +%s)
  take=$((end - start))
  echo "Importing ISO spends ${take} seconds"

}


#!/bin/bash -e

# Copyright 2023 Authors of kubean-io
# SPDX-License-Identifier: Apache-2.0

TARGET_ARCH=${TARGET_ARCH:-""}
OCI_PATH=${OCI_PATH:-"offline-images"}
REGISTRY_ADDR=${REGISTRY_ADDR:-""}
REGISTRY_USER=${REGISTRY_USER:-""}
REGISTRY_PASS=${REGISTRY_PASS:-""}

#============================#
###### Manifest Merge ######
#============================#

function image::log_info() { echo -e "\033[32m[info] $*\033[0m"; }
function image::log_warn() { echo -e "\033[33m[warn] $*\033[0m"; }
function image::log_erro() { echo -e "\033[31m[err] $*\033[0m" && exit 1; }

function image::get_image_archs() {
  local image_name=$1
  echo "$(podman manifest inspect "${image_name}" 2>&1 | grep architecture | awk '{print $2}' | sed 's/"\|,//g' | sed ':a;N;$!ba;s/\n/ /g')"
}

function image::merge_multi_arch() {
  local img_name=$1
  
  if [[ -z "${img_name}" ]]; then
    image::log_erro "empty image name"
  fi

  local copy_args="oci:${OCI_PATH}:${img_name}"
  local manifest_list_name="${img_name}-manifest"
  local src_image_name="${REGISTRY_ADDR}/${img_name}"
  local target_image_name="${src_image_name}-${TARGET_ARCH}"
  local copy_failed_list=$(cd "$(dirname "$0")";pwd)/copy_image_failed.list

  ### Push {registry_address}/{image_name}:{tag}-{target_arch} to registry.
  image::log_info "import image from ${copy_args} to ${target_image_name}"
  skopeo copy --insecure-policy --quiet --retry-times=3 --src-tls-verify=false --dest-tls-verify=false \
    "${copy_args}" docker://"${target_image_name}" >/dev/null
  if [[ $? -ne 0 ]]; then
    image::log_warn "skopeo copy ${copy_args} failed!"
    echo "${img_name}" >>"${copy_failed_list}"
    return 0
  fi

  ### Detect if {registry_address}/{image_name}:{tag} image is not in the registry.
  if [[ $(podman manifest inspect "${src_image_name}" 2>&1) == *"unknown"* ]]; then
    image::log_info "${src_image_name} not found in registry ${REGISTRY_ADDR}"

    image::log_info "[manifest create] manifest list name: ${manifest_list_name}"
    podman manifest create --insecure --amend "${manifest_list_name}" "${target_image_name}"

    image::log_info "push manifest ${manifest_list_name}"
    podman manifest push "${manifest_list_name}" "${src_image_name}" >/dev/null
    return 0
  fi

  local is_contain_target_arch="false"
  local ori_archs=$(image::get_image_archs "${src_image_name}")
  image::log_info "original manifest arch: [${ori_archs}]"

  if [[ "${ori_archs}" == "" ]]; then
    ### The image {registry_address}/{image_name}:{tag} is in the registry, But manifest lists is not implemented.
    image::log_info "[manifest create] the manifest is not a list, add original image into list"
    podman manifest create --amend "${manifest_list_name}" "${src_image_name}"
    local origin_arch=$(podman manifest inspect "${manifest_list_name}" | awk -F: '/"architecture"/ {print $2}' | sed 's/[", ]//g')
    if [[ "${origin_arch}" != "${TARGET_ARCH}" ]]; then
      image::log_info "image retag from ${src_image_name} to ${src_image_name}-${origin_arch}"
      skopeo copy --insecure-policy --quiet --retry-times=3 --src-tls-verify=false --dest-tls-verify=false \
        docker://"${src_image_name}" docker://"${src_image_name}-${origin_arch}" >/dev/null
      podman manifest create --amend "${manifest_list_name}" "${src_image_name}-${origin_arch}"
    fi
  else
    for arch_item in ${ori_archs}; do
      if [ "${TARGET_ARCH}" == "${arch_item}" ]; then
        image::log_warn "skipping to push since it already exists in remote"
        return
      fi
    done
    ### The image {registry_address}/{image_name}:{tag} is in the registry, And manifest lists is implemented.
    image::log_info "the manifest is a list, push original arch into list"
    for arch_item in ${ori_archs}; do
      image::log_info "adding ${arch_item} into manifest list.."
      local image_name
      if [[ "${arch_item}" == "${TARGET_ARCH}" ]]; then
        is_contain_target_arch="true"
        image_name="${target_image_name}"
      else
        image_name="${src_image_name}-${arch_item}" 
      fi
      image::log_info "[manifest create] integration of pre-existing architectures: ${image_name}"
      podman manifest create --amend "${manifest_list_name}" "${image_name}"
    done
  fi

  if [[ "${is_contain_target_arch}" == "false" ]]; then
    image::log_info "[manifest create] integrating target architecture: ${target_image_name}"
    podman manifest create --amend "${manifest_list_name}" "${target_image_name}"
  fi
  podman manifest push "${manifest_list_name}" "${src_image_name}" >/dev/null
}

function image::show_multi_arch() {
  local img_name=$1

  if [ -z "${img_name}" ]; then
    image::log_erro "emtpy image name"
  fi

  local src_image_name="${REGISTRY_ADDR}/${img_name}"
  local ori_archs=$(image::get_image_archs "${src_image_name}")
  if [ -n "${ori_archs}" ]; then
    echo "${src_image_name} [${ori_archs}]"
  else
    image::log_warn "${src_image_name} empty architecture"
  fi
}

function image::pre_processing() {
  # Check if registry addr is empty
  if [[ -z "${REGISTRY_ADDR}" ]]; then
    image::log_erro "registry address cannot be empty."
  fi
  # Check if skopeo is not installed
  if [[ ! -x "$(command -v skopeo)" ]]; then
    image::log_erro "skopeo should be installed."
  fi
  # Check if podman is not installed
  if [[ ! -x "$(command -v podman)" ]]; then
    image::log_erro "podman should be installed."
  fi
  # Check if the podman version matches
  local podman_version='4.4.4'
  local current_podman_version=$(podman --version | awk '{print $3}')
  if [ ${podman_version} != ${current_podman_version} -a $(echo -e "${current_podman_version}\n${podman_versoin}" | sort -rV | head -1) == "${podman_version}" ]; then
    image::log_erro "Check podman version mismatch. [expected version: ${podman_version}]"
  fi

  # set registry inseure config for podman
  mkdir -p /etc/containers/registries.conf.d
  cat >/etc/containers/registries.conf.d/myregistry.conf <<EOF
[[registry]]
location="${REGISTRY_ADDR}"
insecure=true
EOF
  # skopeo login
  if [[ -n "${REGISTRY_USER}" ]] && [[ -n "${REGISTRY_PASS}" ]]; then
    if ! skopeo login "${REGISTRY_ADDR}" -u "${REGISTRY_USER}" -p "${REGISTRY_PASS}" --tls-verify=false; then
      image::log_erro "failed to login to ${REGISTRY_ADDR}"
    fi
  fi

  [ "$OCI_PATH" == "offline-images" -a ! -d $OCI_PATH ] && tar -xzf offline-images.tar.gz
  [ ! -s "${OCI_PATH}/images.list" ] && image::log_erro "${OCI_PATH}/images.list not found or empty"

  [ -n "$TARGET_ARCH" ] && return
  TARGET_ARCH=$(skopeo inspect oci:$OCI_PATH:$(head -1 $OCI_PATH/images.list) | awk -F: '/Architecture/ {print $2}' | sed 's/[[:space:]",]//g')
}

function image::images_list_handler() {
  local func_name=$1
  local stime=${SECONDS}
  while read -r line; do ${func_name} "${line}"; done <<<"$(cat "${OCI_PATH}/images.list")"
  image::log_info "spend $((SECONDS - stime)) seconds"
}

function image::batch_merge_multi_arch() {
  image::pre_processing
  image::images_list_handler image::merge_multi_arch
}

function image::batch_show_multi_arch() {
  image::pre_processing
  image::images_list_handler image::show_multi_arch
}

function image::batch_remove_manifests() {
  local manifest_list=$(podman images | grep manifest)
  if [[ "${manifest_list}" == "" ]]; then
    image::log_warn "current local manifest list is empty."
    return
  fi
  while read -r line; do
    local img_repo=$(echo "${line}" | awk '{print $1}')
    local img_tag=$(echo "${line}" | awk '{print $2}')
    if [[ -z "${img_repo}" ]]; then
      image::log_erro "failed to get img_repo for line: ${line}"
    fi
    if [[ -z "${img_tag}" ]]; then
      image::log_erro "failed to get img_tag for line: ${line}"
    fi
    local manifest_list_name="${img_repo}:${img_tag}"
    image::log_info "remove manifest: ${manifest_list_name}"
    podman manifest rm "${manifest_list_name}" >/dev/null
  done <<<"${manifest_list}"
}
# Override upstream
function image::log_info() { log_info $*; }
function image::log_warn() { log_warn $*; }
function image::log_erro() { log_erro $*; }
function image::images_list_handler() {
  local func_name=$1
  local stime=${SECONDS}
  while read -r line; do
    if save_multi_arch_images $line
    then
      continue
    fi
    if [ "$func_name" = "image::merge_multi_arch" ]; then
      sched::emit "${func_name} \"${line}\""
    else
      $func_name $line
    fi
  done <<<"$(cat "${OCI_PATH}/images.list")"
  sched::wait_all_tasks
  image::log_info "spend $((SECONDS - stime)) seconds"
}

function image::gen_images_list() {
  local offline_path=$1

  > "$offline_path/oci/images.list"
  for sub_path in $(ls -d $offline_path/*/ | grep -v 'multi-arch'); do
    if [ -f "$sub_path/images.list" ]; then
      awk '!/^$/ {print $2}' "$sub_path/images.list" >> "$offline_path/oci/images.list"
    fi
  done
}

function save_multi_arch_images(){
   local imageName=$1
   local image=""
   for image in "${CHECK_MULTI_ARCH_IMAGES[@]}"
   do
     if [[ "$imageName" == *"$image"* ]]; then
       return 0
     fi
   done
   return 1
}

# POSIX SH portable semver 2.0 comparison tool.

# This bash script compares pre-releases alphabetically as well (number < lowerCaseLetter < upperCaseLetter)
#
# returns 1 when A greater than B
# returns 0 when A equals B
# returns -1 when A lower than B
#
# This software was built with the help of the following sources:
# https://stackoverflow.com/a/58067270
# https://www.unix.com/man-page/posix/1posix/cut/
# https://stackoverflow.com/questions/51052475/how-to-iterate-over-the-characters-of-a-string-in-a-posix-shell-script
#
# From https://github.com/Ariel-Rodriguez/sh-semversion-2

semver2::debug() {
  if [ "$debug" = "debug" ]; then printf "DEBUG: %s$1 \n"; fi
}

# params char
# returns Integer
semver2::ord() {
  printf '%d' "'$1"
}


semver2::isNumber() {
  string=$1
  char=""
  while true; do
    substract="${string#?}"    # All but the first character of the string
    char="${string%"$substract"}"    # Remove $rest, and you're left with the first character
    string="$substract"
    # no more chars to compare then success
    if [ -z "$char" ]; then
      printf "true"
      return 1
    fi
    # break if some of the chars is not a number
    if [ "$(semver2::ord "$char")" -lt 48 ] || [ "$(semver2::ord "$char")" -gt 57 ]; then
      printf "false"
      return 0
    fi
  done
}

# params string {String}, Index {Number}
# returns char
semver2::getChar() {
  string=$1
  index=$2
  cursor=-1
  char=""
  while [ "$cursor" != "$index" ]; do
    substract="${string#?}"    # All but the first character of the string
    char="${string%"$substract"}"    # Remove $rest, and you're left with the first character
    string="$substract"
    cursor=$((cursor + 1))
  done
  printf "%s$char"
}

semver2::outcome() {
  result=$1
  printf "%s$result\n"
}


semver2::compareNumber() {
  if [ -z "$1" ] && [ -z "$2" ]; then
    printf "%s" "0"
    return
  fi

  [ $(($2 - $1)) -gt 0 ] && printf "%s" "-1"
  [ $(($2 - $1)) -lt 0 ] && printf "1"
  [ $(($2 - $1)) = 0 ] && printf "0"
}

semver2::compareString() {
  result=false
  index=0
  while true
  do
    a=$(semver2::getChar "$1" $index)
    b=$(semver2::getChar "$2" $index)

    if [ -z "$a" ] && [ -z "$b" ]
    then
      printf "0"
      return
    fi

    ord_a=$(semver2::ord "$a")
    ord_b=$(semver2::ord "$b")

    if [ "$(semver2::compareNumber "$ord_a" "$ord_b")" != "0" ]; then
      printf "%s" "$(semver2::compareNumber "$ord_a" "$ord_b")"
      return
    fi

    index=$((index + 1))
  done
}

semver2::includesString() {
  string="$1"
  substring="$2"
  if [ "${string#*"$substring"}" != "$string" ]
  then
    printf "1"
    return 1    # $substring is in $string
  fi
  printf "0"
  return 0    # $substring is not in $string
}

semver2::removeLeadingV() {
  printf "%s${1#v}"
}

# https://github.com/Ariel-Rodriguez/sh-semversion-2/pull/2
# Spec #2 https://semver.org/#spec-item-2
# MUST NOT contain leading zeroes
semver2::normalizeZero() {
  next=$(printf %s "${1#0}")
  if [ -z "$next" ]; then
    printf %s "$1"
  fi
  printf %s "$next"
}

semver2::semver_compare() {
  firstParam=$1 #1.2.4-alpha.beta+METADATA
  secondParam=$2 #1.2.4-alpha.beta.2+METADATA
  debug=${3:-1}
  verbose=${4:-1}

  [ "$verbose" = "verbose" ] && set -x

  version_a=$(printf %s "$firstParam" | cut -d'+' -f 1)
  version_a=$(semver2::removeLeadingV "$version_a")
  version_b=$(printf %s "$secondParam" | cut -d'+' -f 1)
  version_b=$(semver2::removeLeadingV "$version_b")

  a_major=$(printf %s "$version_a" | cut -d'.' -f 1)
  a_minor=$(printf %s "$version_a" | cut -d'.' -f 2)
  a_patch=$(printf %s "$version_a" | cut -d'.' -f 3 | cut -d'-' -f 1)
  a_pre=""
  if [ "$(semver2::includesString "$version_a" -)" = 1 ]; then
    a_pre=$(printf %s"${version_a#"$a_major.$a_minor.$a_patch-"}")
  fi

  b_major=$(printf %s "$version_b" | cut -d'.' -f 1)
  b_minor=$(printf %s "$version_b" | cut -d'.' -f 2)
  b_patch=$(printf %s "$version_b" | cut -d'.' -f 3 | cut -d'-' -f 1)
  b_pre=""
  if [ "$(semver2::includesString "$version_b" -)" = 1 ]; then
    b_pre=$(printf %s"${version_b#"$b_major.$b_minor.$b_patch-"}")
  fi

  a_major=$(semver2::normalizeZero  "$a_major")
  a_minor=$(semver2::normalizeZero  "$a_minor")
  a_patch=$(semver2::normalizeZero  "$a_patch")
  b_major=$(semver2::normalizeZero  "$b_major")
  b_minor=$(semver2::normalizeZero  "$b_minor")
  b_patch=$(semver2::normalizeZero  "$b_patch")

  unit_types="MAJOR MINOR PATCH"
  a_normalized="$a_major $a_minor $a_patch"
  b_normalized="$b_major $b_minor $b_patch"

  semver2::debug "Detected: $a_major $a_minor $a_patch identifiers: $a_pre"
  semver2::debug "Detected: $b_major $b_minor $b_patch identifiers: $b_pre"

  #####
  #
  # Find difference between Major Minor or Patch
  #

  cursor=1
  while [ "$cursor" -lt 4 ]
  do
    a=$(printf %s "$a_normalized" | cut -d' ' -f $cursor)
    b=$(printf %s "$b_normalized" | cut -d' ' -f $cursor)
    if [ "$a" != "$b" ]
    then
      semver2::debug "$(printf %s "$unit_types" | cut -d' ' -f $cursor) is different"
      semver2::outcome "$(semver2::compareNumber "$a" "$b")"
      return
    fi;
    semver2::debug "$(printf "%s" "$unit_types" | cut -d' ' -f $cursor) are equal"
    cursor=$((cursor + 1))
  done

  #####
  #
  # Find difference between pre release identifiers
  #

  if [ -z "$a_pre" ] && [ -z "$b_pre" ]; then
    semver2::debug "Because both are equals"
    semver2::outcome "0"
    return
  fi

  # Spec 11.3 a pre-release version has lower precedence than a normal version:
  # 1.0.0 < 1.0.0-alpha
  if [ -z "$a_pre" ]; then
    semver2::debug "Because A is the stable release. Pre-release version has lower precedence than a released version"
    semver2::outcome "1"
    return
  fi
   # 1.0.0-alpha < 1.0.0
  if [ -z "$b_pre" ]; then
    semver2::debug "Because B is the stable release. Pre-release version has lower precedence than a released version"
    semver2::outcome "-1"
    return
  fi


  isSingleIdentifier() {
    substract="${2#?}"
    if [ "${1%"$2"}" = "" ]; then
      printf "true"
      return 1;
    fi
    return 0
  }

  cursor=1
  while [ $cursor -lt 5 ]
  do
    a=$(printf %s "$a_pre" | cut -d'.' -f $cursor)
    b=$(printf %s "$b_pre" | cut -d'.' -f $cursor)

    semver2::debug "Comparing identifier $a with $b"

    # Exit when there is nothing else to compare.
    # Most likely because they are equals
    if [ -z "$a" ] && [ -z "$b" ]
    then
      semver2::debug "are equals"
      semver2::outcome "0"
      return
    fi;

    # Spec #11 https://semver.org/#spec-item-11
    # Precedence for two pre-release versions with the same major, minor, and patch version
    # MUST be determined by comparing each dot separated identifier from left to right until a difference is found

    # Spec 11.4.4: A larger set of pre-release fields has a higher precedence than a smaller set, if all of the preceding identifiers are equal.

    if [ -n "$a" ] && [ -z "$b" ]; then
      # When A is larger than B and preidentifiers are 1+n
      # 1.0.0-alpha.beta.1 1.0.0-alpha.beta
      # 1.0.0-alpha.beta.1.2 1.0.0-alpha.beta.1
      semver2::debug "Because A has larger set of pre-identifiers"
      semver2::outcome "1"
      return
    fi

    # When A is shorter than B and preidentifiers are 1+n
    # 1.0.0-alpha.beta 1.0.0-alpha.beta.d
    # 1.0.0-alpha.beta 1.0.0-alpha.beta.1.2
    if [ -z "$a" ] && [ -n "$b" ]; then
      semver2::debug "Because B has larger set of pre-identifiers"
      semver2::outcome "-1"
      return
    fi

    # Spec #11.4.1
    # Identifiers consisting of only digits are compared numerically.
    if [ "$(semver2::isNumber "$a")" = "true" ] || [ "$(semver2::isNumber "$b")" = "true" ]; then

      # if both identifiers are numbers, then compare and proceed
      # 1.0.0-beta.3 1.0.0-beta.2
      if [ "$(semver2::isNumber "$a")" = "true" ] && [ "$(semver2::isNumber "$b")" = "true" ]; then
        if [ "$(semver2::compareNumber "$a" "$b")" != "0" ]; then
          semver2::debug "Number is not equal $(semver2::compareNumber "$a" "$b")"
          semver2::outcome "$(semver2::compareNumber "$a" "$b")"
          return
        fi
      fi

      # Spec 11.4.3
      # 1.0.0-alpha.1 1.0.0-alpha.beta.d
      # 1.0.0-beta.3 1.0.0-1.2
      if [ "$(semver2::isNumber "$a")" = "false" ]; then
        semver2::debug "Because Numeric identifiers always have lower precedence than non-numeric identifiers."
        semver2::outcome "1"
        return
      fi
      # 1.0.0-alpha.d 1.0.0-alpha.beta.1
      # 1.0.0-1.1 1.0.0-beta.1.2
      if [ "$(semver2::isNumber "$b")" = "false" ]; then
        semver2::debug "Because Numeric identifiers always have lower precedence than non-numeric identifiers."
        semver2::outcome "-1"
        return
      fi
    else
      # Spec 11.4.2
      # Identifiers with letters or hyphens are compared lexically in ASCII sort order.
      # 1.0.0-alpha 1.0.0-beta.alpha
      if [ "$(semver2::compareString "$a" "$b")" != "0" ]; then
        semver2::debug "cardinal is not equal $(semver2::compareString a b)"
        semver2::outcome "$(semver2::compareString "$a" "$b")"
        return
      fi
    fi

    # Edge case when there is single identifier exaple: x.y.z-beta
    if [ "$cursor" = 1 ]; then

      # When both versions are single return equals
      # 1.0.0-alpha 1.0.0-alpha
      if [ -n "$(isSingleIdentifier "$b_pre" "$b")" ] && [ -n "$(isSingleIdentifier "$a_pre" "$a")" ]; then
        semver2::debug "Because both have single identifier"
        semver2::outcome "0"
        return
      fi

      # Return greater when has more identifiers
      # Spec 11.4.4: A larger set of pre-release fields has a higher precedence than a smaller set, if all of the preceding identifiers are equal.

      # When A is larger than B
      # 1.0.0-alpha.beta 1.0.0-alpha
      if [ -n "$(isSingleIdentifier "$b_pre" "$b")" ] && [ -z "$(isSingleIdentifier "$a_pre" "$a")" ]; then
        semver2::debug "Because of single identifier, A has more pre-identifiers"
        semver2::outcome "1"
        return
      fi

      # When A is shorter than B
      # 1.0.0-alpha 1.0.0-alpha.beta
      if [ -z "$(isSingleIdentifier "$b_pre" "$b")" ] && [ -n "$(isSingleIdentifier "$a_pre" "$a")" ]; then
        semver2::debug "Because of single identifier, B has more pre-identifiers"
        semver2::outcome "-1"
        return
      fi
    fi

    # Proceed to the next identifier because previous comparition was equal.
    cursor=$((cursor + 1))
  done
}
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
`
