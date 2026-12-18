# 命令行参考

所有命令都在工作树内运行，并从当前目录读取 `.tome/config.toml`。

命令接受 **`<commit>`** 时，可以使用分支名或 4 到 64 个十六进制字符的提交哈希前缀。服务端模式下，本地不存在的引用会先被获取。

## 通用约定

- **标准输出**承载命令结果，**标准错误**承载进度。重定向输出不会混入日志。
- **`--dry-run`** 预览写入类命令，不改变任何内容。与 `--json` 一起使用时预览可供程序解析。部分命令只允许 `--json` 与 `--dry-run` 同时出现。
- **`--json`** 在检查类命令中以结构化数据代替文本输出。

## init

```text
tome init [flags]
```

在当前目录创建仓库。`.tome/config.toml` 已存在时拒绝执行。

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `--mode` | `local` | `local` 或 `server` |
| `--remote` | — | 远端文件夹，本地模式必需 |
| `--endpoint` | — | 服务端 URL，服务端模式必需 |
| `--repo` | — | 仓库名，服务端模式必需 |
| `--token` | — | 发送给服务端的 Bearer token |
| `--chunker` | `fixed` | `fixed` 或 `fastcdc` |

默认分支是 `main`。

## clone

```text
tome clone <endpoint> <repo> <dir>
```

在 `<dir>` 初始化服务端模式工作副本，获取分支并检出。目标目录必须不存在。

| 参数 | 含义 |
| --- | --- |
| `--token` | 发送给服务端的 Bearer token |
| `--branch`、`-b` | 要检出的分支（默认 `main`） |

## serve

```text
tome serve --storage <dir> [flags]
```

运行协调服务端，`--storage` 必需。

| 参数 | 默认值 | 含义 |
| --- | --- | --- |
| `--listen` | `127.0.0.1:8080` | 监听地址 |
| `--token` | — | 除健康检查外所有路由所需的 Bearer token |
| `--acl` | — | 仓库名到 token 的映射文件 |
| `--audit` | — | 每个请求追加一行到此文件 |
| `--audit-json` | `false` | 审计条目改为 JSON 行 |
| `--quota-objects` | `0` | 每仓库最大对象数，`0` 表示不限 |
| `--quota-bytes` | `0` | 每仓库最大对象与元数据字节数，`0` 表示不限 |
| `--s3-bucket` | — | 把对象存入此 S3 兼容存储桶 |
| `--s3-endpoint` | `s3.amazonaws.com` | S3 兼容端点主机 |
| `--s3-region` | `us-east-1` | 存储桶区域 |
| `--s3-prefix` | — | 所有仓库共享的键前缀 |
| `--s3-path-style` | `false` | 用路径而不是主机名寻址存储桶 |
| `--s3-insecure` | `false` | 对象存储使用明文 HTTP |

## status

```text
tome status [flags]
```

以 `A`、`M`、`D` 显示工作树变更；服务端模式下还显示相对最近获取上游的领先/落后状态。

| 参数 | 含义 |
| --- | --- |
| `--deep` | 忽略状态索引，对所有文件重新哈希 |
| `--json` | 输出 `branch`、`changes` 和 `upstream` |

## commit

```text
tome commit -m <message> [flags]
```

为全部被跟踪文件记录快照；给出选择参数时只记录选中的路径。选中的路径采用当前工作树状态，其余已跟踪文件保留 `HEAD` 版本。选中的已跟踪路径如果已不存在，会记录为删除；从未被跟踪的选中路径会被忽略，因此过期的列表仍能提交其余内容。

| 参数 | 含义 |
| --- | --- |
| `--message`、`-m` | 提交信息（必需） |
| `--deep` | 忽略状态索引，对所有文件重新哈希 |
| `--path`、`-p` | 只提交这些路径（可重复） |
| `--selection-file` | 从包含 `selected` 数组的 JSON 文件读取要提交的路径 |

成功时输出 `[<分支> <短哈希>] <信息>`，无变化时输出 `nothing to commit, working tree clean`。检出日志未完成时拒绝提交。

## log

```text
tome log [<commit>] [flags]
```

从当前分支或 `<commit>` 开始，按从新到旧显示历史。

| 参数 | 含义 |
| --- | --- |
| `--max-count`、`-n` | 限制提交数量 |
| `--json` | 输出 `hash`、`author`、`date`、`message`、`unpushed` |

服务端模式下，已获取上游没有覆盖到的提交标记为 `(unpushed)`。

## show

```text
tome show <commit>:<path>
```

把快照中的一个文件写到标准输出，不触碰工作树。内容在流式输出时校验哈希。

## ls

```text
tome ls <commit> [flags]
```

按路径排序列出快照中的每条路径，格式为 `大小<TAB>路径`。

| 参数 | 含义 |
| --- | --- |
| `--json` | 输出包含 `path` 和 `size` 的条目 |

## diff

```text
tome diff [<commit>] [<commit>] [flags]
```

无参数时比较工作树与分支头；一个提交时比较工作树与该提交；两个提交时比较两个快照。

| 参数 | 含义 |
| --- | --- |
| `--json` | 输出包含 `path`、`kind`、`old_size`、`new_size` 的条目 |

文本输出为 `A<TAB>大小<TAB>路径`、`M<TAB>旧 -> 新<TAB>路径` 或 `D<TAB>大小<TAB>路径`。

## restore

```text
tome restore <commit>:<path> [flags]
```

把一个文件或目录下的全部文件从快照写回工作树，并刷新状态索引。

| 参数 | 含义 |
| --- | --- |
| `--force`、`-f` | 覆盖本地修改 |
| `--dry-run` | 只分类目标，不写入 |
| `--json` | 输出 `commit`、`files`、`unchanged`、`blocked`（需要 `--dry-run`） |

## branch

```text
tome branch [name]
tome branch --delete <name> [--force] [--dry-run]
tome branch --move <old> <new> [flags]
```

无参数时列出分支；给出名称时在当前头创建分支。

| 参数 | 含义 |
| --- | --- |
| `--delete`、`-d` | 删除分支 |
| `--move`、`-m` | 重命名分支 |
| `--force`、`-f` | 即使没有其他分支可达其提交也删除 |
| `--dry-run` | 只报告分支是否可以删除 |
| `--json` | 输出分支列表或删除预览 |

如果分支的提交无法从其他任何分支和已获取上游到达，`--delete` 会拒绝。`--force` 和 `--dry-run` 只适用于 `--delete`；`--delete` 与 `--move` 互斥。

## switch

```text
tome switch <branch> [flags]
```

检出分支。分支名为 `-` 时回到上一个检出的分支。

| 参数 | 含义 |
| --- | --- |
| `--force`、`-f` | 丢弃本地修改 |
| `--dry-run` | 报告将变更的文件、阻挡项和锁定路径，不切换 |
| `--json` | 以 JSON 输出预览（需要 `--dry-run`） |

## export

```text
tome export <commit|branch> <dir> [flags]
```

把快照物化为不含 `.tome/` 的普通目录。

| 参数 | 含义 |
| --- | --- |
| `--force`、`-f` | 导出到非空目录 |
| `--clean` | 删除快照中不存在的条目；隐含 `--force` |
| `--dry-run` | 报告将写入或删除的内容 |
| `--json` | 输出 `commit`、`files`、`unchanged`、`removed`、`blocked`（需要 `--dry-run`） |

## verify

```text
tome verify [flags]
```

校验对象完整性并交叉检查元数据。

| 参数 | 含义 |
| --- | --- |
| `--remote` | 校验存储后端内容（默认） |
| `--local` | 重新哈希本地对象缓存 |
| `--repair` | 重新下载损坏的缓存对象（需要 `--local`） |
| `--json` | 输出 `mode`、`files`、`chunks`、`objects`、`repairs`、`issues` |

发现问题时命令以错误退出。

## gc

```text
tome gc [flags]
```

清理没有分支可达的元数据和对象，然后修剪本地缓存。

| 参数 | 含义 |
| --- | --- |
| `--dry-run` | 报告将删除的内容 |
| `--grace` | 保留比此时长更新的不可达对象（本地模式，默认 `1h`） |
| `--max-size` | 按最旧优先驱逐不可达缓存对象，直到缓存不超过此字节数 |
| `--json` | 输出清理和缓存修剪计数 |

## fetch

```text
tome fetch
```

下载分支元数据，直到遇到已有的第一个提交。更新上游引用，不触碰工作树或本地分支。仅服务端模式。

## pull

```text
tome pull [flags]
```

获取、尽可能快进本地分支，并检出结果。

| 参数 | 含义 |
| --- | --- |
| `--force`、`-f` | 丢弃本地修改 |
| `--dry-run` | 获取并报告提交、文件、阻挡项和锁定路径，不更新 |
| `--json` | 以 JSON 输出预览（需要 `--dry-run`） |

## push

```text
tome push [flags]
```

上传缺失对象，再上传提交包，最后推进分支引用。

| 参数 | 含义 |
| --- | --- |
| `--dry-run` | 报告提交和缺失对象，不上传 |
| `--json` | 以 JSON 输出预览（需要 `--dry-run`） |

## rebase

```text
tome rebase [flags]
```

把本地提交重放到服务端头。每次重放都是按路径的三方合并。

| 参数 | 含义 |
| --- | --- |
| `--force`、`-f` | 丢弃本地修改 |
| `--ours` | 所有冲突保留本地提交的文件 |
| `--theirs` | 所有冲突采用远端头的文件 |
| `--dry-run` | 报告重放和冲突，不写入 |
| `--json` | 以 JSON 输出预览（需要 `--dry-run`） |

不使用 `--ours` 或 `--theirs` 时，命令会针对每个冲突路径询问：保留本地、采用远端、两者都保留或中止。中止后分支保持原样。

## remote

```text
tome remote migrate <path> [--dry-run] [--json]
tome remote list [--json]
tome remote branches [repo] [--json]
tome remote remove <repo> --yes
```

- `migrate` 把全部对象和元数据复制并校验到新的本地远端，然后把工作副本指向新位置。仅本地模式。
- `list` 输出仓库的对象数、字节数、元数据字节数和配额。需要服务端 token。
- `branches` 列出当前配置仓库或 `<repo>` 的分支。
- `remove` 删除仓库及其对象。需要服务端 token 和 `--yes`。

## version

```text
tome version
```

输出版本、提交、构建日期和 Go 运行时。

## JSON 输出

`--json` 适用于：

- 检查类命令：`status`、`ls`、`diff`、`log`、`branch` 列表、`verify`、`gc`、`remote list`、`remote branches`，以及 `branch --delete --dry-run`；
- dry-run 预览：`pull`、`push`、`switch`、`rebase`、`restore`、`export` 和 `remote migrate`。

会改变状态的写入类命令只接受与 `--dry-run` 一起使用的 `--json`。
