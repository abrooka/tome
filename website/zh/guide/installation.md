# 安装

## 使用 Go 安装

如果你有 Go 1.26.5 或更高版本：

```sh
go install github.com/abrooka/tome/cmd/tome@latest
```

二进制会放到 `$(go env GOPATH)/bin` 或 `$GOBIN`。请确认该目录在 `PATH` 中。

## 从源码构建

```sh
git clone https://github.com/abrooka/tome.git
cd tome
go build -o tome ./cmd/tome
```

把 `tome` 放到你存放可执行文件的位置，或直接在仓库目录中运行。

## 验证安装

```sh
tome version
```

输出包含版本、提交、构建日期和 Go 运行时：

```text
tome 0.1.0-alpha.1 (commit abc1234, built 2026-12-06, go1.26.5)
```

## 平台说明

- 支持 **Windows、Linux 和 macOS**。文件路径以 UTF-8 和 `/` 存储，在与文件系统交互的边界处转换。
- 在 Windows 上，检出一份文件之前，TOME 会检测被其他程序占用的文件并统一报告，而不是写到一半才失败。
- 本地模式不需要数据库服务或后台进程。内嵌的 SQLite 数据库就在仓库目录中。

## 下一步

- [快速开始](/zh/guide/quickstart)
- [核心概念](/zh/guide/concepts)
