# TOME 架构

TOME（Tracked Object Manifest Engine）是一个用于对大型二进制资产进行版本管理的 CLI。
它把不可变、按内容寻址的对象存放在可插拔的存储层中，并在提交中记录工作树的快照（“清单”）。
历史是线性的：每个提交至多只有一个父提交，客户端在推送前先拉取远端的最新状态。

## 概念

- **存储层** —— 持有仓库数据的后端。它可以是本地文件夹、挂载卷（NAS、网络驱动器）、
  对象存储（S3、COS、OSS、MinIO），或将来的适配器。适配器暴露原子重命名、条件写入、
  分片上传、最大对象大小和校验和支持等能力；核心根据这些能力选择策略。
- **服务端** —— 可选的协调程序（`tome serve`）。它持有仓库元数据并校验推送。
  单用户工作流不需要服务端，而且服务端是与存储层分离的角色：同一个仓库可以在服务端
  之后使用任何受支持的存储后端。
- **工作树** —— 存放用户文件的目录。相邻的 `.tome/` 目录只保存本地状态。
- **对象** —— 以内容 SHA-256 寻址的不可变字节。对象永远不会被覆盖。
- **分块** —— 作为更大文件一部分的对象。小文件存为单个对象；大文件超过阈值后拆分。
- **文件索引** —— 对于分块文件，它是有序的分块哈希列表加上整文件哈希。
- **清单（Manifest）** —— 工作树的快照：逻辑路径到文件哈希与文件元数据的映射。
- **提交（Commit）** —— 一个按内容寻址的不可变对象，包含父提交、作者、消息、时间戳和
  清单哈希。
- **分支（Branch）** —— 指向某个提交的命名指针。

## 运行模式

### 本地模式

`tome init --mode local` 使用基于文件夹的存储层。没有服务端进程；客户端直接在存储层中
打开仓库元数据。此模式零运行时依赖，并假定只有一个写入者。

本地模式要求元数据后端具备文件语义：随机写、可靠的文件锁定和原子重命名。本地文件夹或
挂载卷满足要求；对象存储不满足，因为它无法承载 SQLite 数据库。对象存储在服务端模式下
作为 blob 后端受支持。

### 服务端模式

`tome init --mode server --endpoint <url> --repo <name>` 把权威元数据保留在服务端。
工作副本在 `.tome/repo.db` 中保存本地元数据缓存，把对象暂存到本地 `.tome/objects` 缓存
（因此可以离线提交），并通过 `/v1` 与服务端交换提交包；推送会先补齐服务端缺失的对象。
服务端要求时，`--token` 用于认证客户端。客户端从不写存储层的 `_meta/` 目录。服务端
（`tome serve --storage <dir>`）拥有存储层，可以在一个根目录下托管多个仓库。
`tome clone <endpoint> <repo> <dir>` 一步完成此类工作副本的初始化与分支检出。

### 单一二进制

客户端与服务端是同一个二进制；`serve` 子命令选择服务端角色。一台主机可以同时兼任两者：
为一个仓库运行服务端，同时从另一个远端克隆不同的仓库。

## 事实来源

- 本地模式：存储层中的元数据数据库是权威来源。
- 服务端模式：由服务端持有的元数据是权威来源。
- 本地 `.tome/` 目录始终是可重建的缓存加上工作状态（状态索引、检出日志、对象缓存）。
  `tome fsck --rebuild` 会从权威来源重建它。
- 本地损坏或篡改不得损坏远端：元数据更新经由服务端（服务端模式）或经由共享数据库
  （本地模式，单写入者），而对象是不可变的。

## 仓库布局

工作副本：

```text
<worktree>/
├── .tome/
│   ├── config.toml    # remote, author, chunker settings, index mode
│   ├── meta.db        # working DB: stat index, journal, caches (rebuildable)
│   ├── repo.db        # server mode only: repository metadata cache
│   ├── objects/       # immutable local object cache
│   └── tmp/           # staging for atomic downloads, uploads and assembly
└── ... user files
```

存储层：

```text
<storage>/
├── _meta/
│   ├── format                          # format version
│   ├── refs/heads/<branch>.json        # branch pointers
│   ├── commits/<aa>/<hash>.json        # commit objects
│   ├── manifests/<aa>/<hash>.json      # snapshot manifests
│   ├── files/<aa>/<file-hash>.json     # chunk lists for chunked files
│   └── repo.db                         # metadata DB (authoritative in local
│                                       # mode; owned by the server in server
│                                       # mode, which stores it under <root>/<repo>/_meta)
├── objects/
│   ├── <aa>/<hash>                     # immutable whole files and chunks
│   └── tmp/<uuid>                      # upload staging
```

## 规范化对象

所有元数据对象都是 UTF-8 JSON，键已排序，使用 LF 行尾，且没有无关空白。对象的哈希是
其规范化字节的 SHA-256，因此相同的逻辑内容总是产生相同的哈希。

提交：

```json
{
  "author": { "email": "dev@example.com", "name": "Dev" },
  "created_at": "2026-12-05T10:00:00.123456789Z",
  "manifest": "<sha256>",
  "message": "Update cover art",
  "parent": "<sha256>",
  "schema": 1
}
```

分支名不属于提交；分支只是指针。

清单：

```json
{
  "entries": [
    {
      "path": "logo/main.psd",
      "file": "<sha256>",
      "size": 734003200,
      "mtime": "2026-12-04T18:30:00Z",
      "mode": 420
    }
  ],
  "schema": 1
}
```

条目按路径排序。变更检测只使用路径和文件哈希；`mtime` 是保留的元数据，检出时会还原
（见[工作副本设计](worktree.zh-CN.md)）。

## 数据模型概览

SQLite 数据库共用一套 schema（见 [SQLite 表结构](schema.zh-CN.md)）：

- `repo.db` —— 权威元数据：引用、提交、清单、清单条目、文件与分块。本地模式下位于
  存储层；服务端模式下由服务端持有，客户端在 `.tome/repo.db` 保留缓存副本。
- `.tome/meta.db` —— 单个工作树的工作状态：状态索引、检出状态与日志、对象缓存、待上传。

工作库始终可重建，永远不会成为事实来源。

## 路径

路径以 UTF-8 存储，使用 `/` 分隔，相对于工作树根。绝对路径、`..` 和反斜杠会被拒绝。
平台相关的大小写处理和 Unicode 规范化在[工作副本设计](worktree.zh-CN.md)中描述。

## 设计约束

- 提交是完整快照；不存储差异。
- 小文件存为单个对象；大文件超过可配置阈值后分块，使用固定大小或内容定义（`fastcdc`）
  分块。始终记录整文件哈希。
- 历史是线性的；没有 DAG 合并。
- 对象不可变，永不覆盖。
- 代码、注释、提交消息和面向用户的 README 使用英文编写。

## v1 范围之外

- 对象存储上的无服务端元数据协议。
- 签名提交与作者身份验证。
- 符号链接、硬链接和备用数据流。
