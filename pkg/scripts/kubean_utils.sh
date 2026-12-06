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
