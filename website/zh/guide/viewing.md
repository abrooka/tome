# 查看与还原文件

查看分支内容不一定要先检出。下面这些命令从对象存储读取，并校验读到内容。

## 引用提交

大多数命令接受 `<commit>`：

- 分支名，例如 `main`；
- 4 到 64 个十六进制字符的提交哈希前缀，例如 `9f3c2a1`。

服务端模式下，本地不存在的分支或提交会先被获取，因此新建的工作副本也能直接使用这些命令。

## 读取单个文件

```sh
tome show main:artwork.psd > copy.psd
```

`show` 把文件写到标准输出，不触碰工作树。内容在流式输出时校验哈希。大文件的进度输出到标准错误，重定向标准输出不会混入进度信息。

## 列出快照

```sh
tome ls main
```

```text
734003200	artwork.psd
1024	notes.txt
```

每行是 `大小<TAB>路径`，按路径排序。`--json` 返回由 `path` 和 `size` 组成的数组。

## 比较快照

```sh
tome diff              # 工作树与当前分支头
tome diff main         # 工作树与 main
tome diff main alt     # 两个快照
```

输出字母与 `status` 一致：

```text
A	2048	new-logo.psd
M	1048576 -> 2097152	artwork.psd
D	512	old-notes.txt
```

`--json` 返回包含 `path`、`kind` 的条目，适用时还会带 `old_size` / `new_size`。TOME 只比较文件哈希和大小，从不输出二进制 diff。

## 还原文件

```sh
tome restore main:artwork.psd
tome restore main:assets/          # 目录下的全部文件
```

`restore` 把快照中的文件写回工作树，并刷新状态索引，但不切换分支。

- 内容已经一致的文件直接接受。
- 有本地修改的文件会被阻止，除非加 `--force`。
- 写入任何内容前，会先校验全部目标。

先预览：

```sh
tome restore --dry-run main:artwork.psd
tome restore --dry-run --json main:artwork.psd
```

预览会把目标分为待写入、已一致和被本地修改阻止三类。`--json` 返回 `commit`、`files`、`unchanged` 和 `blocked`。

## 导出快照

```sh
tome export main ./release
```

`export` 把快照写入一个不含 `.tome/` 的普通目录。目标目录必须不存在或为空，除非使用：

- `--force`——写入非空目录；
- `--clean`——删除快照中不存在的条目，使目录与快照完全一致（隐含 `--force`）。

`tome export --dry-run main ./release` 会报告将写入多少文件、多少文件已一致、`--clean` 会删除多少条目，以及非空目录是否会阻止导出。

在写入或删除任何内容之前，`export` 会检查每个目标的独占访问，被占用的文件会让操作报错并指出路径。

## 下一步

- [服务端模式](/zh/guide/collaboration)
- [命令行参考](/zh/reference/cli)
