# 快速开始

本页先完整走一遍本地模式的操作，再给出服务端模式的对应命令。所有命令都在工作树内运行——也就是存放待管理文件的那个目录。

## 本地模式

本地模式把仓库放在一个文件夹里，没有服务端进程，假定同一时间只有一个写入者。

### 1. 创建仓库

```sh
mkdir demo
cd demo
tome init --remote ../demo-remote
```

本地模式下 `--remote` 是必需的。目录不存在时会自动创建。`tome init` 会建立：

- 工作树中的 `.tome/`，保存本地状态和对象缓存；
- 远端目录中的 `_meta/` 和 `objects/`，保存权威仓库数据。

默认分支是 `main`。

### 2. 添加文件并提交

把要管理的文件复制进来或创建好，然后检查并提交：

```sh
tome status
tome commit -m "first snapshot"
```

```text
$ tome status
A artwork.psd
A notes.txt

$ tome commit -m "first snapshot"
[main 1a2b3c4] first snapshot
```

`tome commit` 默认会为全部被跟踪文件做快照，因此用 `.tomeignore` 控制排除项。加 `--path <path>`（可重复）或 `--selection-file <file>` 可以只记录工作树的一部分。

### 3. 查看历史

```sh
tome log
tome log -n 1
tome log main
```

### 4. 在分支上工作

```sh
tome branch alt
tome switch alt
# ... 修改文件 ...
tome commit -m "alt work"
tome switch -          # 回到上一个分支
```

在大型目录切换前，先预览：

```sh
tome switch --dry-run alt
```

### 5. 不检出直接读取文件

```sh
tome show main:artwork.psd > copy.psd
tome ls main
tome diff
tome diff main alt
```

### 6. 还原或导出

```sh
tome restore --dry-run main:artwork.psd
tome restore --force main:artwork.psd
tome export main ./exported
```

`restore` 把文件写回工作树，除非加 `--force`，否则不会覆盖本地修改。`export` 把快照物化成一个不含 `.tome/` 的普通目录。

## 服务端模式

服务端模式把权威元数据放在协调服务端上，允许多个客户端共享同一个仓库。

### 1. 启动服务端

```sh
tome serve --storage ./storage --listen 0.0.0.0:8080 --token secret
```

### 2. 创建工作副本

在客户端机器上：

```sh
mkdir demo
cd demo
tome init --mode server \
  --endpoint http://server:8080 \
  --repo demo \
  --token secret
```

也可以一步克隆已有仓库：

```sh
tome clone http://server:8080 demo ./demo --token secret
```

### 3. 提交并共享

```sh
tome status
tome commit -m "first snapshot"
tome push

tome fetch          # 只下载分支元数据
tome pull           # 快进并检出
tome rebase         # 把本地提交重放到服务端头
```

提交可以离线完成，推送是单独的步骤。认证、配额、S3 存储和冲突处理见[服务端模式](/zh/guide/collaboration)。

## 下一步

- [核心概念](/zh/guide/concepts)
- [日常操作](/zh/guide/workflow)
- [命令行参考](/zh/reference/cli)
