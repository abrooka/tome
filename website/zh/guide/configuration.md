# 配置

工作副本由 `.tome/config.toml` 配置。`tome init` 写入初始版本；没有对应命令行参数的设置可以直接编辑该文件。

## 示例

```toml
mode = "local"
branch = "main"
previous_branch = ""

[remote]
type = "file"
path = "/data/demo-remote"

[author]
name = "Dev"
email = "dev@example.com"

[chunk]
chunker = "fixed"
threshold = 67108864   # 64 MiB
size = 8388608         # 8 MiB

[index]
mode = "auto"
```

服务端模式的工作副本使用 `remote.type = "http"`，并填写 `endpoint`、`repo` 和 `token`。

## 字段参考

| 字段 | 默认值 | 含义 |
| --- | --- | --- |
| `mode` | `local` | `local` 或 `server` |
| `branch` | `main` | 当前检出的分支 |
| `previous_branch` | — | `tome switch -` 的目标 |
| `remote.type` | `file` / `http` | 远端适配器，由模式决定 |
| `remote.path` | — | 本地模式下的远端文件夹 |
| `remote.endpoint` | — | 服务端模式下的服务端 URL |
| `remote.repo` | — | 服务端上的仓库名 |
| `remote.token` | — | 发送给服务端的 Bearer token |
| `author.name` | 操作系统用户名 | 提交中记录的作者名 |
| `author.email` | — | 提交中记录的作者邮箱 |
| `chunk.chunker` | `fixed` | `fixed` 或 `fastcdc` |
| `chunk.threshold` | 64 MiB | 超过此大小的文件会被分块 |
| `chunk.size` | 8 MiB | 固定分块大小，或 `fastcdc` 的目标大小 |
| `index.mode` | `auto` | `auto`、`strict` 或 `fast` |

`tome init` 会校验该文件。非法的模式、远端、分块算法、分块大小或分支名会在使用仓库前被拒绝。

## 分块

小于等于 `chunk.threshold` 的文件存为单个对象。更大的文件被拆成分块，分块作为独立对象存储，顺序列表记录在文件索引中。相同的分块只存一份，上传时会跳过远端已有的分块。

初始化时用 `--chunker` 选择算法：

```sh
tome init --remote ../remote --chunker fastcdc
```

- **`fixed`** 按固定偏移切分，适合在版本之间保持对齐的内容去重。
- **`fastcdc`** 按内容定义的边界切分。如果在大文件开头插入或删除字节，后续大多数分块仍然相同，依然能去重。

分块算法和分块大小按文件记录，因此一个仓库可以同时包含两种分块列表。修改设置只影响之后的提交。

## 状态索引模式

TOME 维护状态索引，使 `status`、`commit` 和 `switch` 不必重新哈希未变化的文件。只有大小、修改时间、变更时间和文件身份都匹配时，文件才会被视为未变化。

| 模式 | 行为 |
| --- | --- |
| `auto` | 探测文件系统；只有变更时间和纳秒时间戳可靠时才使用状态缓存 |
| `strict` | 在 status 和 commit 时始终哈希内容；任何文件系统上都正确，但更慢 |
| `fast` | 只比较大小和修改时间；无法检测恢复了两者的修改 |

`tome status --deep` 和 `tome commit --deep` 会忽略配置模式，强制哈希。

## 作者身份

`author.name` 默认为操作系统用户名，`author.email` 默认为空。两者都是信息性字段：提交是内容寻址的，作者由客户端声明，没有密码学验证。

## Token 存储

服务端模式下，`remote.token` 以明文保存在 `.tome/config.toml`。在共享机器上应限制文件权限，日常客户端优先使用按仓库分配的 token，而不是服务端 token。

## 忽略规则

工作树根目录的 `.tomeignore` 用于将路径排除在扫描之外。完整语法见[日常操作](/zh/guide/workflow)。

## 下一步

- [完整性与维护](/zh/guide/maintenance)
- [命令行参考](/zh/reference/cli)
