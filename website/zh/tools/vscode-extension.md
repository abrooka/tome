# VS Code 扩展

Tome Graph 把 TOME 工作目录搬进 VS Code：用图形查看分支历史、检查一次提交包含什么、创建和切换分支，并在编辑器里直接提交工作树变更。

扩展位于 TOME 仓库的 `integrations/vscode` 目录。它调用 `tome` 命令行，因此与终端共享同一份仓库、引用和对象存储。

## 准备工作

- VS Code 1.85 或更高版本。
- 一个 TOME 工作目录，即包含 `.tome/config.toml` 的文件夹。
- `tome` 在 `PATH` 中，或稍后为其配置完整路径。

**在提交上新建分支**需要支持 `tome branch <name> <commit>` 的 CLI。可用 `tome version` 确认版本。

## 安装

扩展尚未发布到 Marketplace，先从源码构建安装：

```sh
cd integrations/vscode
npm install
npm run compile
npx @vscode/vsce package
code --install-extension tome-graph-0.1.0.vsix
```

安装后重载窗口。

如果要开发扩展本身，用 VS Code 打开 `integrations/vscode` 并按 `F5`。请在随后弹出的“扩展开发主机”窗口中操作；源码窗口不会加载扩展。

## 界面语言

扩展会跟随 VS Code 的显示语言，目前内置英文和简体中文（`zh-cn`）。在命令面板中运行 **Configure Display Language** 切换语言，然后重新加载窗口。

## 打开仓库

把工作目录作为文件夹打开。扩展会在工作区根目录及其上级目录中查找 `.tome/config.toml`。

如果工作目录在其他位置，直接指定：

```json
{
  "tomeGraph.repositoryPath": "D:/assets/design-repo"
}
```

如果 `tome` 不在 `PATH` 中，配置完整路径：

```json
{
  "tomeGraph.binaryPath": "C:/tools/tome.exe"
}
```

## 打开提交图

有三个入口：

- 左下角状态栏的 `Tome: <分支>` 条目；
- 命令面板中的 **Tome: Show Repository Graph**；
- 源代码管理视图标题栏中的提交图按钮。

保存文件、窗口重新获得焦点以及点击 **Refresh** 时，面板都会刷新。

## 阅读提交图

![Tome 提交图：分支、提交、工作树变更与远端状态](/guide/vscode/graph.png)

历史面板为每个本地分支画一条泳道：

- 分支徽章标在对应分支指向的提交上；
- 当前分支和尚未推送的提交有标记；
- 多个分支共享的提交会汇聚到同一条泳道。

点击提交可查看详情：消息、作者、日期、完整哈希、父提交，以及相对父提交变更的文件。首个提交展示完整快照。

![提交详情：消息、作者、日期、哈希与变更文件](/guide/vscode/commit-details.png)

工作树区域列出新增、修改和删除的路径，点击路径即可在编辑器中打开。在源代码管理视图中，相同的变更分为**提交清单**和**本地更改**：使用行内的 `+`/`−` 按钮（或分组标题上的操作）在两组之间移动路径，提交操作只记录提交清单。清单保存在 `.tome/selection.json` 中，因此每个编辑器窗口看到相同的选择，已经列入清单的路径在修改后会以最新内容提交。

服务端模式下，远端区域列出服务器上的分支，以及它们与本地是已同步、领先、落后还是尚未获取。尚未拉到本地的远端头会显示为灰色提交，只有元数据，获取之后才能查看内容。**Push** 上传当前分支的提交并推进服务器分支；**Fetch** 只下载远端分支元数据，不改动本地引用。提交行和当前分支的右键菜单也提供 Push、Pull 和 Fetch，提交后可以直接推送。

## 操作提交与分支

右键提交行：

| 操作 | 作用 |
| --- | --- |
| **Create Branch Here…** | 输入名称，执行 `tome branch <名称> <提交>`。 |
| **Switch to `<分支>`** | 当该提交上有非当前分支的本地分支时出现。 |
| **Push Current Branch** | 仅服务端模式；执行 `tome push`。 |
| **Pull Current Branch** | 仅服务端模式；执行 `tome pull`，快进并检出当前分支。 |
| **Fetch Remote** | 仅服务端模式；执行 `tome fetch`。 |
| **Restore Files from This Commit…** | 输入路径后执行 `tome restore <提交>:<路径>`；遇到本地修改时会询问是否覆盖。 |
| **Copy Commit Message** | 复制完整提交信息。 |
| **Copy Commit Hash** | 复制完整哈希。 |

右键 Branches 区域里的分支：

| 操作 | 作用 |
| --- | --- |
| **Push Branch** | 仅当前分支且为服务端模式；执行 `tome push`。 |
| **Pull Branch** | 仅当前分支且为服务端模式；执行 `tome pull`。 |
| **Switch** | 把工作树切换到该分支。 |
| **Rename** | 重命名分支，当前分支保持不变。 |
| **Delete** | 二次确认；若 CLI 报告有提交不可达，会再提供强制删除。 |

切换分支时不会覆盖已修改的文件；请先提交或还原，与命令行行为一致。

## 在源代码管理中提交

Tome 会注册为源代码管理提供方，与 Git 并列显示：

- **Changes** 组列出工作树变更；
- 在输入框填写消息后按 `Ctrl+Enter`，或点击 Tome 仓库标题栏的勾选按钮；
- 同一工具栏中还有 **Graph**、**Refresh**，服务端模式下还有 **Push** 和 **Fetch**。

![Tome 在源代码管理视图中：变更、提交信息输入框与工具栏操作](/guide/vscode/source-control.png)

只有在存在工作树变更时才会显示提交按钮。VS Code 不允许第三方扩展在原生输入框内放置按钮，因此按钮位于仓库标题栏，输入框占位文字会提示它的位置。

## 设置项

| 设置 | 默认值 | 说明 |
| --- | --- | --- |
| `tomeGraph.binaryPath` | `tome` | CLI 路径。只写名称时从 `PATH` 解析。 |
| `tomeGraph.repositoryPath` | 空 | 要打开的工作目录。相对路径从第一个工作区文件夹算起；留空则自动探测。 |
| `tomeGraph.logLimit` | `300` | 每个分支最多加载的提交数（10–5000）。 |
| `tomeGraph.refreshOnSave` | `true` | 保存文件或窗口重新获得焦点后刷新。 |

## 常见问题

| 现象 | 处理 |
| --- | --- |
| 没有状态栏入口或提交图为空 | 打开包含 `.tome/config.toml` 的目录，或设置 `tomeGraph.repositoryPath`。 |
| 提示 `tome CLI not found` | 把 `tomeGraph.binaryPath` 指向可执行文件。 |
| **Create Branch Here…** 报用法错误 | CLI 版本过旧，升级 `tome`。 |
| 远端分支缺失或过期 | 点击 **Fetch**。 |
| **Push** 被拒绝 | 服务器只接受快进更新。先 **Fetch**，整合分支后再次推送。 |
| 看不到提交按钮 | 工作树是干净的，或状态尚未加载；点 **Refresh**。 |
| 升级扩展后变更不显示 | 重载窗口。 |

## 限制

- TOME 按哈希和大小比较文件，扩展不提供文本 diff；二进制资产没有逐行视图。
- 远端历史需要先获取；未获取的远端头只有元数据。
- 提交图通过 CLI 读取状态。仓库很大且 `tomeGraph.logLimit` 较高时，首次加载会稍慢。

## 下一步

- [分支与切换](/zh/guide/branches)
- [服务端模式](/zh/guide/collaboration)
- [命令行参考](/zh/reference/cli)
