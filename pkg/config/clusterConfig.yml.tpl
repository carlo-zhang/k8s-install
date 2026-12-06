apiVersion: k8s-install.io/v1alpha1
kind: ClusterConfig
metadata:
  creationTimestamp: null
spec:
  clusterName: my-cluster

  # Kind bootstrap cluster settings.
  tinderKind:
    instanceName: k8s-installer
    resourcesMountPath: /var/lib/k8s-install/kind
    timeZoneFilePath: /etc/localtime
    ipFamily: ipv4
    kubeAPIServerPort: 16443
    registryPort: 5000
    minioServerPort: 9000
    minioConsolePort: 9001
    chartmuseumPort: 8081

  # SSH private key used when a node does not specify ansiblePass.
  #privateKeyPath: /root/.ssh/id_rsa

  # Optional external etcd nodes. Omit to run etcd on control-plane nodes.
  #etcdNodes:
  #  - nodeName: etcd-1
  #    ip: 192.168.10.11
  #    ansibleUser: root
  #    ansiblePass: password

  masterNodes:
  {{- range $idx, $e := .Options.MasterNode }}
    - nodeName: "master-{{ $idx }}"
      ip: 192.168.10.11
      ansibleUser: root
      ansiblePass: password
      #ansibleSSHPort: "22"
      #ansibleExtraArgs: "ansible_python_interpreter='/usr/bin/python3'"
      #nodeLabels: {}
      #nodeTaints: []
  {{- end }}

  {{- if ne (len .Options.WorkerNode) 0 }}
  workerNodes:
  {{- range $idx, $e := .Options.WorkerNode }}
    - nodeName: "worker-{{ $idx }}"
      ip: 192.168.10.21
      ansibleUser: root
      ansiblePass: password
      #ansibleSSHPort: "22"
      #ansibleExtraArgs: "ansible_python_interpreter='/usr/bin/python3'"
      #nodeLabels: {}
      #nodeTaints: []
  {{- end }}
  {{- end }}

  # Offline package root copied from a generated air-gap bundle.
  fullPackagePath: /root/offline-k8s

  osRepos:
    type: builtin
    isoPath: /root/system.iso
    osPackagePath: /root/offline-k8s/kubean-release/os-pkgs.tar.gz
    skipValidateOSPackage: false

  binaries:
    type: builtin

  imagesAndCharts:
    type: builtin

  kubeanVersion: v0.34.2
  k8sVersion: v1.34.7

  network:
    cni: calico
    clusterCIDR: 10.233.64.0/18
    serviceCIDR: 10.233.0.0/18

  cri:
    criProvider: containerd
    #criVersion: 2.0.0
    skipProvision: false

  ntpServer:
    - 0.pool.ntp.org
    - ntp1.aliyun.com
    - ntp.ntsc.ac.cn

  renewCerts:
    mode: cyclical
    oneTimeValidDays: "36500"

  # Values passed directly to Kubespray through Kubean.
  kubeanConfig: |-
    ntp_enabled: true
    ntp_manage_config: true
    metrics_server_enabled: true
    kube_cert_validity_period: 876000h
    kube_ca_cert_validity_period: 876000h
    calico_version: v3.30.7

  # Optional Kubernetes API audit configuration.
  #auditConfig:
  #  logPath: /var/log/audit/kube-apiserver-audit.log
  #  logHostPath: /var/log/kubernetes/audit
  #  logMaxAge: 30
  #  logMaxBackups: 10
  #  logMaxSize: 100
