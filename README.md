# k8s-install

`k8s-install` 是一个独立的开源 Kubernetes 快速安装项目，面向在线和离线环境，
通过 Kind 引导集群与 Kubean 在多节点服务器上部署 Kubernetes。

## 主要能力

- 创建临时 Kind 引导集群
- 导入 Kubernetes 二进制、镜像、Helm Chart、OS 软件包和系统 ISO
- 通过 Kubean 安装目标 Kubernetes 集群
- 支持自定义节点、NTP、容器运行时、网络插件和证书有效期
- 安装完成后获取 kubeconfig，并校验 API Server 与节点 Ready 状态
- 使用同一套源码构建 Kylin、Ubuntu、Rocky Linux 等系统的完整离线资源包

## 快速开始

生成并修改节点配置：

```bash
./k8s-install generate-config \
  --install-mode cluster-create \
  --access-type builtin \
  --master 1 \
  --worker 2 \
  --output clusterConfig.yaml
```

导入离线资源并安装：

```bash
./k8s-install import-artifact \
  -c clusterConfig.yaml \
  --offline-path /path/to/offline-package

./k8s-install cluster-create -c clusterConfig.yaml
```

## 通用离线包

离线包采用 profile 驱动，不为 Kylin、Ubuntu、Rocky 复制多套源码。目前预置：

- Kylin V10 SP3 AMD64
- Ubuntu 22.04 AMD64
- Ubuntu 24.04 AMD64
- Rocky Linux 8 AMD64
- Rocky Linux 9 AMD64

修改 `profiles/bundles.json` 后，CI 会校验 Kubean 官方 Release 资产及 Kubernetes
支持矩阵。完整离线包由带大磁盘的自托管 GitHub Actions Runner 构建。

详见 [通用离线包流水线](docs/offline-bundle-pipeline.md)。

## 项目状态

当前仓库正在把已经验证过的 Kylin V10 SP3 安装流程抽象为通用 profile。
每个新增操作系统和版本组合在正式发布前都应完成对应系统的端到端安装验收。
