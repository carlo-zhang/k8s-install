# k8s-install

`k8s-install` 是一个独立的开源 Kubernetes 快速安装工具，面向在线及离线环境。
它使用 Kind 创建引导集群，并通过 Kubean 在多台服务器上部署 Kubernetes 集群。

`v0.0.2` 离线发行版支持 **Kubernetes v1.36.5**，配套 **Kubean v0.40.4**；
已有的 Kubernetes v1.34.7 profile 继续保留。

## 主要能力

- 创建临时 Kind 引导集群
- 导入 Kubernetes 二进制、镜像、Helm Chart、OS 软件包和系统 ISO
- 通过 Kubean 安装多控制节点、多工作节点 Kubernetes 集群
- 配置节点 SSH、NTP、容器运行时、Calico 和集群网络
- 配置 Kubernetes CA 及组件证书有效期
- 安装结束后获取 kubeconfig，并校验 API Server 与节点 Ready 状态
- 使用同一套源码构建 Kylin、Ubuntu、Rocky Linux 等系统的离线包

本项目专注于 Kubernetes 安装，不依赖应用平台，也不安装服务网格、存储、中间件、
可观测组件或业务应用。

## 安装流程

一次完整安装包含六个步骤：

1. 创建 Kind 引导集群
2. 安装 MinIO、镜像仓库、Chart 仓库及 Kubean
3. 导入 ISO、OS 软件包和 Kubernetes 二进制
4. 导入 Kubernetes 及网络插件镜像
5. 导入 Helm Chart
6. 通过 Kubean 创建目标集群并执行就绪校验

Kind 仅作为安装期间的引导和资源服务集群；真正的 Kubernetes 集群安装在
`clusterConfig.yaml` 指定的目标节点上。

## 环境要求

- Linux AMD64 安装机
- `root` 用户或等效权限
- Docker 或 Podman 已安装并正常运行
- 安装机能够通过 SSH 访问全部目标节点
- 安装机与目标节点网络互通
- 离线场景准备与目标系统匹配的 ISO 和离线资源包

## 快速开始

### 1. 检查安装器

```bash
chmod +x k8s-install
./k8s-install version
./k8s-install --help
```

### 2. 生成配置

生成一个包含 1 个控制节点和 2 个工作节点的配置：

```bash
./k8s-install generate-config \
  --install-mode cluster-create \
  --access-type builtin \
  --master 1 \
  --worker 2 \
  --output clusterConfig.yaml
```

编辑 `clusterConfig.yaml`，至少修改：

- `spec.clusterName`
- `spec.masterNodes` 和 `spec.workerNodes`
- `spec.fullPackagePath`
- `spec.osRepos.isoPath` 和 `spec.osRepos.osPackagePath`
- `spec.kubeanVersion` 和 `spec.k8sVersion`
- `spec.network`、`spec.cri` 和 `spec.ntpServer`

完整示例见 [`sample/clusterConfig.yaml`](sample/clusterConfig.yaml)。

节点可以使用密码：

```yaml
masterNodes:
  - nodeName: master-01
    ip: 192.168.10.11
    ansibleUser: root
    ansiblePass: password
```

也可以配置 `spec.privateKeyPath`，使用 SSH 私钥登录。

### 3. 配置 NTP、Calico 和证书

```yaml
k8sVersion: v1.34.7

network:
  cni: calico
  clusterCIDR: 10.233.64.0/18
  serviceCIDR: 10.233.0.0/18

ntpServer:
  - 10.0.0.10
  - ntp1.aliyun.com

kubeanConfig: |-
  ntp_enabled: true
  ntp_manage_config: true
  metrics_server_enabled: true
  kube_cert_validity_period: 876000h
  kube_ca_cert_validity_period: 876000h
  calico_version: v3.30.7
```

`876000h` 等于 100 年。修改 Calico 版本时，需要确认目标节点 CPU 指令集及
Kubernetes/Kubean 兼容性。

### 4. 导入离线资源

```bash
./k8s-install import-artifact \
  --clusterConfig ./clusterConfig.yaml \
  --offline-path /root/offline-k8s \
  --iso-path /root/ubuntu-24.04-live-server-amd64.iso \
  --os-pkgs-path /root/offline-k8s/kubean-release/os-pkgs-ubuntu2404-v0.34.2.tar.gz
```

系统 ISO 由使用者提供，不包含在通用离线包中。ISO、OS 软件包、目标节点操作系统和
CPU 架构必须相互匹配。

### 5. 安装 Kubernetes

```bash
./k8s-install cluster-create \
  --clusterConfig ./clusterConfig.yaml
```

查看生成的脚本但不执行：

```bash
./k8s-install cluster-create \
  --clusterConfig ./clusterConfig.yaml \
  --dry-run
```

若安装在第 3 步失败，可从第 3 步继续：

```bash
./k8s-install cluster-create \
  --clusterConfig ./clusterConfig.yaml \
  --steps 3+
```

查看步骤列表：

```bash
./k8s-install print-steps
```

## 安装结果校验

```bash
export KUBECONFIG=/path/to/generated/kube.conf
kubectl cluster-info
kubectl get nodes -o wide
kubectl get pods -A
```

所有节点应为 `Ready`，核心系统 Pod 应正常运行。

验证 Metrics API：

```bash
kubectl get deployment -n kube-system metrics-server
kubectl top nodes
kubectl top pods -A
```

## 重置集群

重置属于破坏性操作，程序会要求输入 `YES` 确认：

```bash
./k8s-install cluster-reset \
  --clusterConfig ./clusterConfig.yaml
```

仅清理 Kind 引导集群：

```bash
./k8s-install cluster-reset \
  --clusterConfig ./clusterConfig.yaml \
  --kind-only
```

## 通用离线包

离线包由 [`profiles/bundles.json`](profiles/bundles.json) 管理，不为不同操作系统复制
多套安装器源码。目前预置以下 AMD64 profile：

| Profile | 操作系统 | Kubean | Kubernetes |
| --- | --- | --- | --- |
| `kylin-v10sp3-amd64` | Kylin V10 SP3 | v0.34.2 | v1.34.7 |
| `ubuntu-2204-amd64` | Ubuntu 22.04 | v0.34.2 | v1.34.7 |
| `ubuntu-2404-amd64` | Ubuntu 24.04 | v0.34.2 | v1.34.7 |
| `rocky-8-amd64` | Rocky Linux 8 | v0.34.2 | v1.34.7 |
| `rocky-9-amd64` | Rocky Linux 9 | v0.34.2 | v1.34.7 |
| `ubuntu-2204-k8s-1.36.5-amd64` | Ubuntu 22.04 | v0.40.4 | v1.36.5 |
| `ubuntu-2404-k8s-1.36.5-amd64` | Ubuntu 24.04 | v0.40.4 | v1.36.5 |
| `rocky-8-k8s-1.36.5-amd64` | Rocky Linux 8 | v0.40.4 | v1.36.5 |
| `rocky-9-k8s-1.36.5-amd64` | Rocky Linux 9 | v0.40.4 | v1.36.5 |

只校验资源计划：

```bash
./hack/build-airgap-bundle.sh \
  --kubean-version=v0.34.2 \
  --k8s-version=v1.34.7 \
  --os=ubuntu2404 \
  --arch=amd64 \
  --plan-only
```

构建完整离线包：

```bash
./hack/build-airgap-bundle.sh \
  --kubean-version=v0.34.2 \
  --k8s-version=v1.34.7 \
  --os=ubuntu2404 \
  --arch=amd64 \
  --output-dir=/data/offline-output \
  --installer-binary=./k8s-install
```

详细说明见 [`docs/offline-bundle-pipeline.md`](docs/offline-bundle-pipeline.md)。

## GitHub Actions

- `verify`：编译、测试、E2E 冒烟测试并校验全部 profile。
- `build complete offline bundles`：使用 GitHub Hosted Runner 选择 profile 构建完整离线
  资源包，并将分片文件上传至指定 GitHub Release。

Kylin V10 SP3 + Kubernetes v1.34.7 的发布包名为
`kylinsp3-carlo-kube1.34.7.tar`。Release 中会以分片形式提供，同时附带分片校验文件、
完整 tar 校验文件和一键合并脚本。

构建 `v0.0.2` 的全部 Ubuntu 与 Rocky Linux 离线包时，在流水线中选择
`release:v0.0.2`，并将 Release tag 设置为 `v0.0.2`。

## 获取帮助

```bash
./k8s-install --help
./k8s-install cluster-create --help
./k8s-install import-artifact --help
```

提交问题时，请提供安装器版本、目标操作系统、Kubernetes/Kubean 版本、脱敏后的
`clusterConfig.yaml` 和相关日志。
