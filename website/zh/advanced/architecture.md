# TOME 的工作原理

本页概述设计。完整的工程文档位于仓库的 [`docs/`](https://github.com/abrooka/tome/tree/main/docs) 目录。

## 对象

每个文件都用 SHA-256 计算哈希，哈希就是对象键。对象不可变：写入后永远不会被修改或覆盖。

超过分块阈值的文件被拆成分块，分块也是对象。分块顺序列表（**文件索引**）以整文件哈希为键存储。清单只引用整文件，因此最终完整性校验始终是整文件哈希。

## 提交与清单

提交记录父提交、作者、信息、时间戳和清单哈希。清单列出每条被跟踪路径及其文件哈希、大小、修改时间和模式。

因为提交是完整快照，检出分支就是比较当前清单与目标清单，并写入有差异的路径。整个过程不计算二进制 diff。

历史是线性的：每个提交最多一个父提交，客户端先拉取再推送。分叉通过把本地提交重放到远端头来解决。

## 仓库布局

工作副本：

```text
<worktree>/
├── .tome/
│   ├── config.toml    # 模式、远端、作者、分块、索引模式
│   ├── meta.db        # 状态索引与检出日志（可重建）
│   ├── objects/       # 不可变本地对象缓存
│   ├── repo.db        # 仅服务端模式：仓库元数据缓存
│   └── tmp/           # 原子写入的暂存区
└── ... 用户文件
```

存储层：

```text
<storage>/
├── _meta/
│   ├── format
│   ├── refs/heads/<branch>.json
│   ├── commits/<aa>/<hash>.json
│   ├── manifests/<aa>/<hash>.json
│   ├── files/<aa>/<file-hash>.json
│   └── repo.db
└── objects/
    ├── <aa>/<hash>
    └── tmp/<uuid>
```

## 元数据数据库

仓库使用两个 SQLite 数据库：

- **`repo.db`** 保存权威元数据：引用、提交、清单、文件元数据、文件索引和分块列表。本地模式下它位于远端文件夹；服务端模式下由服务端持有，客户端在 `.tome/repo.db` 保留缓存。
- **`.tome/meta.db`** 保存一个工作树的工作状态：状态索引、检出日志、对象缓存条目和待上传内容。它始终可以重建，永远不是权威数据。

## 检出日志

`switch`、`pull` 或 `rebase` 更新工作树之前，会先写入描述每个计划写入和删除操作的日志。每完成一个操作就标记为完成。如果进程中断，下一次检出会继续剩余操作，而不是从头开始。日志未完成时 `commit` 会拒绝，因此混合状态的树不会被记录成快照。

## 信任模型

- 客户端计算哈希；服务端重新哈希上传内容，并校验结构、存在性和大小。
- 下载在进入缓存前校验哈希，损坏的传输不会污染缓存。
- 提交作者是信息性字段，由客户端声明。签名提交和身份验证尚未实现。
- 服务端拒绝不相关的历史，以及会覆盖客户端尚未获取的分支的引用更新。

## 延伸阅读

- [架构](https://github.com/abrooka/tome/blob/main/docs/architecture.md)
- [存储层与对象设计](https://github.com/abrooka/tome/blob/main/docs/storage.md)
- [工作树、状态索引与检出](https://github.com/abrooka/tome/blob/main/docs/worktree.md)
- [协作、服务端模式与配额](https://github.com/abrooka/tome/blob/main/docs/collaboration.md)
- [元数据 schema](https://github.com/abrooka/tome/blob/main/docs/schema.md)
