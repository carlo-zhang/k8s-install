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

## 自托管 Runner

完整包包含数 GB 的镜像和二进制，使用标签为
`self-hosted, linux, x64, k8s-install-builder` 的 Runner。建议至少：

- 8 vCPU、16 GiB 内存
- 100 GiB 可用磁盘
- 安装 Go、curl、jq、tar、sha256sum、Helm、Skopeo（或 Docker）
- 可访问 GitHub Release、GHCR 和容器镜像仓库

在 Actions 中手工运行 `build complete offline bundles`，选择一个 profile 或 `all`。
产物会按 1900 MiB 切分。下载后执行：

```bash
sha256sum -c PARTS-SHA256SUMS
cat *.tar.part-* > offline-bundle.tar
tar -xf offline-bundle.tar
```

ISO 不进入 GitHub 产物。现场使用与 profile 一致的系统 ISO，通过包内官方
`import_iso.sh` 导入 MinIO；包内文档包含命令模板。
