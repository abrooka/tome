# 日常操作

核心循环很短：看改了什么，提交快照，回顾历史。分支和同步都建立在这个循环之上。

## 查看状态

```sh
tome status
```

`status` 为每条变更路径输出一行，使用类似 Git 的字母：

```text
A artwork.psd
M notes.txt
D old-cover.psd
```

常用变体：

- `tome status --deep` 忽略状态索引，对所有文件重新计算哈希。
- `tome status --json` 返回 `branch`、`changes`，服务端模式下还包括带 `ahead` 和 `behind` 的 `upstream`。

服务端模式下，`status` 比较本地分支与最近一次获取的上游引用。它只读本地元数据，不会联系服务端。

## 提交快照

```sh
tome commit -m "add title screen"
```

```text
[main 9f3c2a1] add title screen
```

默认包含全部被跟踪文件。加 `--path <path>`（可重复）或 `--selection-file <file>` 可以只记录工作树的一部分：选中的路径采用当前状态，其余路径保留 `HEAD` 版本。选中的已跟踪路径如果已不存在，会记录为删除；从未被跟踪的选中路径会被忽略。如果上一次检出仍在日志中未完成，提交会被拒绝，因此中断的检出不会被记录成混合快照。如果没有变化，命令输出 `nothing to commit, working tree clean`。

- `--deep` 忽略状态索引，对所有文件重新计算哈希。
- 计算哈希和存储文件时的进度输出到标准错误，结果仍在标准输出。
- 服务端模式下可以离线提交，之后再推送。

## 回顾历史

```sh
tome log
tome log -n 5
tome log alt
tome log 9f3c2a1
```

`log` 接受分支名或提交哈希前缀。服务端模式下，已获取的上游引用没有覆盖到的提交会标记为 `(unpushed)`。`--json` 返回 `hash`、`author`、`date`、`message` 和 `unpushed` 组成的数组。

## 用 `.tomeignore` 排除文件

在工作树根目录创建 `.tomeignore`，语法是 gitignore 的子集：

```text
# 临时文件
*.tmp
*.bak

# 构建输出
build/
cache/

# 例外：保留这个文件
!build/keep.txt
```

- 空行和 `#` 注释会被忽略。
- `!` 取反前面的规则；`\#` 和 `\!` 匹配字面量开头的字符。
- 开头的 `/` 把模式锚定在工作树根。
- 结尾的 `/` 只匹配目录。
- `*` 和 `?` 在单个路径段内匹配；`**` 匹配任意多段。
- 最后一条匹配的规则生效，被忽略目录下的内容无法再被重新包含。

`.tomeignore` 和其他文件一样被跟踪，因此忽略规则与它所描述的内容一起纳入版本管理。

## 典型的一天

```sh
tome pull                      # 服务端模式：获取远端工作
tome status
# ... 修改资产 ...
tome commit -m "tune lighting"
tome switch --dry-run alt      # 预览分支切换
tome switch alt
# ... 继续修改 ...
tome commit -m "alt lighting"
tome switch -
tome push                      # 服务端模式：共享提交
```

## 机器可读输出

只检查状态的命令支持 `--json`：`status`、`ls`、`diff`、`log`、分支列表、`verify`、`gc` 以及 `remote` 的列表输出。写入类命令只有在 `--dry-run` 时才返回 JSON，因此在脚本中可以先安全地预览再执行。

## 下一步

- [分支与切换](/zh/guide/branches)
- [查看与还原文件](/zh/guide/viewing)
- [配置](/zh/guide/configuration)
