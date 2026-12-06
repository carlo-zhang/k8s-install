# 通用离线包流水线

本项目只维护一套 `k8s-install` 源码。操作系统、Kubernetes 和 Kubean 的组合由
`profiles/bundles.json` 管理，不为每个系统复制一套安装器。

## 增加或修改版本

编辑 `profiles/bundles.json`。`os` 必须与 Kubean Release 资产名一致，例如：

- `kylin-v10sp3`
- `ubuntu2204`
- `ubuntu2404`
- `rocky8`
- `rocky9`

提交或 PR 会运行 `verify`，检查 Kubean Release 中确实存在相应 OS 包，并确认其
支持矩阵包含指定 Kubernetes 版本。校验通过不等于目标系统上的安装验收，发布前仍应
在对应 OS 虚拟机执行一次端到端安装。

## GitHub Actions 构建

完整包包含数 GB 的镜像和二进制。仓库使用 GitHub Hosted Runner 构建，流水线会清理
运行器中与构建无关的预装工具以释放临时磁盘。构建环境需要：

- 安装 Go、curl、jq、tar、sha256sum、Helm、Skopeo（或 Docker）
- 可访问 GitHub Release、GHCR 和容器镜像仓库

在 Actions 中手工运行 `build complete offline bundles`，选择 profile，填写接收离线包的
Release tag。建议每次只构建一个 profile，避免同时占用过多网络和 Release 存储。

Kylin V10 SP3 + Kubernetes 1.34.7 的输出名称为
`kylinsp3-carlo-kube1.34.7.tar`。由于完整包较大，Release 中按 1900 MiB 切分。
下载该 profile 的全部文件后执行包内的合并脚本，例如：

```bash
sha256sum -c PARTS-SHA256SUMS
./merge-kylinsp3-carlo-kube1.34.7.sh
tar -xf kylinsp3-carlo-kube1.34.7.tar
```

ISO 不进入 GitHub 产物。现场使用与 profile 一致的系统 ISO，通过包内官方
`import_iso.sh` 导入 MinIO；包内文档包含命令模板。
