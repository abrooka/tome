# 服务端模式

如果只有一个人、一个写入者，本地模式就够了。当多人或多台机器共享仓库、客户端位于不同网络，或内容需要放进 S3 兼容对象存储时，使用服务端模式。

服务端模式把权威元数据放在协调服务端上，每个客户端使用本地缓存工作。

## 启动服务端

```sh
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret
```

- 客户端和服务端是同一个二进制，`tome serve` 选择服务端角色。
- `--storage` 是必需参数，每个仓库都位于这个根目录下。
- 默认监听 `127.0.0.1:8080`。对外暴露时应使用 `--token`，并由反向代理终止 TLS。
- `GET /v1/health` 不需要认证，返回服务端版本和存储格式。

## 创建工作副本

初始化一个空目录：

```sh
mkdir demo
cd demo
tome init --mode server \
  --endpoint http://server:8080 \
  --repo demo \
  --token secret
```

或克隆已有仓库：

```sh
tome clone http://server:8080 demo ./demo --token secret
tome clone http://server:8080 demo ./demo --branch alt --token secret
```

目标目录必须不存在。`clone` 会初始化工作副本、获取分支并检出，一步完成。

## 同步

```sh
tome status        # 相对最近获取的上游，领先/落后多少
tome fetch         # 只下载分支元数据
tome pull          # 快进分支并检出
tome push          # 上传缺失对象，再上传提交
```

- **`fetch`** 从服务端下载提交，直到遇到客户端已有的第一个提交。它更新上游引用，但不改动工作树和本地分支。
- **`pull`** 先获取，当本地头是服务端头的祖先时快进本地分支，然后检出结果。如果本地分支有服务端没有的提交，`pull` 会拒绝。
- **`push`** 先上传服务端缺失的对象，再上传提交包，最后推进分支引用。如果服务端头不在本地历史中，`push` 会拒绝并提示先拉取。
- **`commit`** 可以离线完成。提交把对象写入本地缓存，之后由 `push` 共享。

先预览开销较大的操作：

```sh
tome pull --dry-run
tome push --dry-run
```

`pull --dry-run` 会像真实拉取一样执行获取，并报告将应用的提交、将变更的文件、会阻止更新的本地改动以及被锁定的路径。`push --dry-run` 报告将上传的提交和缺失对象（含字节数）。两者都支持 `--json`。

## 历史分叉时

历史是线性的。如果你有本地提交而服务端前进了，`push` 会被拒绝。用 rebase 重放你的工作：

```sh
tome rebase            # 对每个冲突路径询问
tome rebase --ours     # 所有冲突保留本地文件
tome rebase --theirs   # 所有冲突保留远端文件
tome rebase --dry-run  # 只报告冲突，不写入
```

因为提交是完整快照，每次重放都是按路径的三方合并：本地提交的旧父提交、本地提交、新的基底。只比较清单，所以冲突检测不需要下载数据块。

路径冲突时可以选择：

- 保留本地文件；
- 采用远端文件；
- 两者都保留——本地文件留在原路径，远端文件在扩展名前加 `.remote` 另存；
- 中止，分支保持原样。

Rebase 会重写提交哈希，保留作者和时间戳，但从不重写数据块。中止时会删除中止前写入的重放提交，分支保持不动。

## 认证与访问控制

- `--token <token>` 要求除健康检查外的所有路由携带 Bearer token。
- `--acl <file>` 按仓库分配额外 token。每行是 `<仓库> <token>`；`*` 覆盖没有单独条目的仓库。未出现在文件中的仓库只接受服务端 token。该文件在启动时读取。
- 服务端 token 或 `*` ACL token 可以管理服务端：列出仓库、列出分支、删除仓库。
- `--audit <file>` 每个请求追加一行（时间、远端地址、方法、路径、状态、耗时）。Token 永远不会被记录。`--audit-json` 改为每行一个 JSON 对象。

按仓库分配的 token 不能删除仓库。

## 配额

```sh
tome serve --storage ./storage --quota-objects 100000 --quota-bytes 1099511627776
```

配额按仓库生效。会导致超限的上传、提交包或引用推进会在存储前以 `413` 失败。重新上传已存在的对象不消耗配额。使用量在服务端进程首次使用某仓库时从存储统计，并在垃圾回收后重新统计，因此仓库打开期间配额是近似值。

## S3 兼容存储

元数据保留在服务端文件系统，对象写入存储桶：

```sh
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...

tome serve --storage ./storage \
  --s3-bucket my-bucket \
  --s3-endpoint s3.us-east-1.amazonaws.com \
  --s3-region us-east-1
```

相关参数：

| 参数 | 用途 |
| --- | --- |
| `--s3-bucket` | 把对象存入此存储桶，而不是存储文件夹 |
| `--s3-endpoint` | S3 兼容端点主机 |
| `--s3-region` | 存储桶区域 |
| `--s3-prefix` | 所有仓库共享的键前缀 |
| `--s3-path-style` | 用路径而不是主机名寻址存储桶（MinIO 等） |
| `--s3-insecure` | 使用明文 HTTP |

凭据来自 `AWS_ACCESS_KEY_ID`、`AWS_SECRET_ACCESS_KEY` 和 `AWS_SESSION_TOKEN`。TOME 自己拆分大文件，因此每个对象都能一次 PUT 完成。

## 管理

在任意服务端模式的工作副本中：

```sh
tome remote list                 # 仓库及其用量、配额
tome remote branches             # 当前配置仓库的分支
tome remote branches demo        # 另一个仓库的分支
tome remote remove demo --yes    # 删除仓库及其对象
```

`tome remote remove` 需要服务端 token。仍指向该仓库的工作副本会保留本地数据；之后一次 push 会重新创建它。

`tome remote migrate <path>` 只在**本地模式**可用。它把全部对象和仓库元数据复制到新的本地远端，逐个校验对象，然后把工作副本指向新位置。旧远端保持不变。

## 兼容性

`fetch` 和 `push` 会先检查服务端的存储格式，格式不一致时拒绝交换数据。早于格式字段的服务端报告格式 `0`，会被视为兼容。

## 下一步

- [完整性与维护](/zh/guide/maintenance)
- [命令行参考](/zh/reference/cli)
