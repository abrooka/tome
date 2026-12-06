[English](README.md) | 简体中文

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="website/public/logo-tight-dark.svg">
    <img src="website/public/logo-tight-light.svg" width="128" alt="TOME logo">
  </picture>
</p>

<h1 align="center">TOME</h1>

<p align="center">
  <strong>被跟踪对象清单引擎（Tracked Object Manifest Engine）</strong><br>
  为大型二进制资产提供 Git 风格的分支与历史版本管理。
</p>

<p align="center">
  <a href="https://github.com/abrooka/tome/releases"><img src="https://img.shields.io/github/v/release/abrooka/tome" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/Go-1.26.5%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.26.5+">
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-lightgrey" alt="Platforms">
  <img src="https://img.shields.io/badge/license-BSD%203--Clause-blue" alt="License">
</p>

TOME（读作 /toʊm/，与英文 home 押韵，末尾的 e 不发音）为大型二进制资产提供版本
管理——设计文件、视频、压缩包、游戏资源等——支持类似 Git 的分支和历史。每次提交都是完整快照；内容按 SHA-256 只存一份，永不覆盖。

- **内容寻址存储。** 每个文件都用 SHA-256 计算哈希。相同字节（整文件或分块）在每个
  仓库中只存一次。
- **整文件快照。** 提交记录全部被跟踪路径的清单，切换分支只是查表，而不是重放差异。
  二进制格式从不做 diff。
- **分块传输。** 超过阈值的文件被切成分块（`fixed` 或内容定义的 `fastcdc`），可并发
  上传下载，并能按分块续传。
- **本地或服务端模式。** 远端可以是一个文件夹，也可以运行内置协调服务端，后端用文件夹
  或任意 S3 兼容存储（AWS S3、MinIO、腾讯云 COS、阿里云 OSS）。
- **默认安全。** 检出带日志且可续传；被占用或在本地修改过的文件会在任何改动之前报告；
  每次读取都会校验哈希。

## 安装

预编译压缩包、Debian 安装包、Windows 安装程序和 macOS 安装包都在
[releases 页面](https://github.com/abrooka/tome/releases)。apt 源、系统服务和自动更新
见[部署指南](docs/deployment.zh-CN.md)。

```sh
go install github.com/abrooka/tome/cmd/tome@latest
```

或使用 Go 1.26.5 及以上版本从源码构建：

```sh
git clone https://github.com/abrooka/tome.git
cd tome
go build -o tome ./cmd/tome
```

## 快速开始（本地模式）

```sh
mkdir demo && cd demo
tome init --remote ../demo-remote      # 使用文件夹作为远端

# 把要版本管理的文件放进目录
tome status
tome commit -m "first snapshot"
tome log

tome branch alt                        # 基于当前分支头创建分支
tome branch old <commit>               # 基于指定提交创建分支
tome switch --dry-run alt              # 预览切换会变更的文件
tome switch alt
# ... 修改文件 ...
tome commit -m "alt work"
tome switch -                          # 回到上一个分支

tome show main:asset.psd > copy.psd   # 不检出直接读取
tome ls main                          # 每行的快照大小与路径
tome diff                             # 工作树与分支头比较
tome restore --dry-run main:asset.psd # 预览还原会写入哪些文件
tome restore --force main:asset.psd   # 把一个文件写回工作树
```

`tome branch --delete` 拒绝删除提交未被其他分支或已获取的上游引用的分支；加 `--force`
可以强制删除。`tome branch --delete <name> --dry-run` 会报告同样的判断，但不删除任何
东西。

`switch`、`pull`、`restore`、`clone` 和 `export` 在写文件时把进度输出到标准错误
（仅当标准错误是终端），`commit` 哈希并暂存快照文件时、`push` 上传时、`fetch` 接收
提交时、`verify --local` 重新哈希缓存对象时、`remote migrate` 复制对象时、`gc`
清理提交、删除本地或服务端对象并驱逐缓存对象时、`rebase` 重放提交及其后的检出时、
`show` 流式输出时也一样；命令结果仍在标准输出。

初始化时加 `--chunker fastcdc` 可选用内容定义分块，这样在大文件开头插入内容后
去重依然有效。

## 快速开始（服务端模式）

```sh
# 在服务端
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret

# 在每台客户端
mkdir demo && cd demo
tome init --mode server --endpoint http://server:8080 --repo demo --token secret

tome commit -m "first snapshot"
tome push
```

其他机器可以直接克隆：

```sh
tome clone http://server:8080 demo ./demo --token secret
```

加 `--branch` 可以检出默认分支之外的分支。

服务端模式的日常操作：

```sh
tome status        # 包含与已获取上游的领先/落后信息
tome fetch         # 只下载分支元数据，不触碰工作树
tome pull          # 快进分支并检出
tome pull --dry-run # 预览拉取会应用的提交、变更的文件和阻挡项
tome rebase        # 把本地提交重放到服务端头
tome rebase --dry-run # 预览重放与冲突，不实际重放
tome push --dry-run # 预览推送会上传的内容
tome log           # 未推送的提交会被标记
```

`tome serve` 还支持 `--acl`（按仓库分配 token）、`--audit`（请求日志，
`--audit-json` 输出 JSON 行）、`--quota-objects` / `--quota-bytes`（按仓库限额）以及
`--s3-bucket`（把对象放进 S3 兼容存储）。

## 命令一览

| 命令 | 用途 |
| --- | --- |
| `init` | 在当前目录创建仓库 |
| `status` | 显示工作树变更与上游分叉 |
| `commit` | 记录工作树的快照 |
| `log [<commit>]` | 从分支或提交前缀查看历史 |
| `show <commit>:<path>` | 把一个文件写到标准输出 |
| `ls <commit>` | 列出快照中的路径 |
| `diff [<commit>] [<commit>]` | 比较两个快照，或工作树与分支头 |
| `restore <commit>:<path>` | 把文件写回工作树 |
| `branch [name]` | 列出、创建、删除或重命名分支 |
| `switch <branch>` | 检出分支（`-` 回到上一个分支） |
| `export <commit> <dir>` | 把快照物化为普通目录 |
| `verify` | 重新哈希存储对象并交叉检查元数据 |
| `gc` | 清理不可达的元数据与对象 |
| `fetch`、`pull`、`push`、`rebase` | 服务端模式同步 |
| `clone` | 初始化并检出服务端仓库 |
| `remote` | 列出仓库/分支、迁移、删除 |
| `serve` | 运行协调服务端 |
| `service` | 安装并控制系统服务 |
| `self-update` | 从 GitHub Release 替换当前二进制 |

`<commit>` 可以是分支名或 4 到 64 个字符的提交哈希前缀。`status`、`ls`、`diff`、
`log`、`branch`、`remote list` 与 `remote branches` 的列表输出、`branch --delete
--dry-run`、`verify`、`gc`、`pull --dry-run`、`push --dry-run`、`switch --dry-run`、
`rebase --dry-run`、`restore --dry-run`、`export --dry-run` 以及 `remote migrate
--dry-run` 支持 `--json`，输出可供其他程序解析。

## 数据如何存储

每个仓库有两个 SQLite 数据库：`repo.db` 保存提交、清单、文件元数据和引用，
`meta.db` 保存本地状态索引与检出日志。大文件被拆成分块，有序分块表存放在以整文件
哈希为键的*文件索引*中；清单只引用整文件，因此最终完整性校验始终是整文件哈希。

对象存放在 `objects/<aa>/<hash>`，本地与服务端布局一致。读取经过 `.tome/objects`
下的本地缓存，并在使用时校验。完整模型见设计文档。

## 仓库结构

- `cmd/tome`、`internal/`：Go CLI 与协调服务端。
- `integrations/`：运行在其他产品内部的第一方集成，每个集成一个子目录（目前是
  `vscode`）。
- `website/`：面向用户的文档站点（VitePress），随 `main` 发布。
- `docs/`：内部工程文档，包括架构、存储、部署和路线图；面向用户的内容放
  `website/`。
- `packaging/`：apt、Debian、macOS 和 Windows 打包输入。
- `examples/`：演示仓库与截图工具。

未来能独立运行的客户端应用放 `apps/`；供外部复用的 Go 库放 `pkg/`。

发布相互独立：CLI 使用 `v*` tag，VS Code 扩展使用 `vscode-v*` tag，文档站随
`main` 部署。

## 文档

- [架构](docs/architecture.zh-CN.md)
- [存储层与对象设计](docs/storage.zh-CN.md)
- [工作树、状态索引与检出](docs/worktree.zh-CN.md)
- [协作、服务端模式与配额](docs/collaboration.zh-CN.md)
- [部署与打包](docs/deployment.zh-CN.md)
- [元数据 schema](docs/schema.zh-CN.md)
- [路线图与待办](docs/roadmap.md)

## 集成

- [VS Code 扩展 Tome Graph](integrations/vscode/README.md) 在 VS Code 中展示本地分支、
  提交历史、工作树变更以及服务端模式下的远端分支，并在源代码管理视图中
  注册 Tome 仓库。

## 状态

本地模式与服务端模式都已可端到端使用。路线图列出了已实现的功能、已知差距和接下来的
里程碑。
