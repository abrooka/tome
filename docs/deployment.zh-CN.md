# 部署指南

TOME 只有一个静态二进制：`tome` 同时是客户端和协调服务端。每次发布都会提供压缩包、
Debian 安装包、Windows 安装程序和 macOS 安装包。

## Linux 服务端

### 从 apt 源安装

软件源位于 <https://apt.brookzhang.com/tome>，由 TOME 归档密钥签名。添加一次即可：

```sh
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://apt.brookzhang.com/tome/tome.gpg \
  | sudo gpg --dearmor -o /etc/apt/keyrings/tome.gpg
echo "deb [signed-by=/etc/apt/keyrings/tome.gpg] https://apt.brookzhang.com/tome stable main" \
  | sudo tee /etc/apt/sources.list.d/tome.list
sudo apt update
sudo apt install tome
```

安装包会写入 `/usr/bin/tome`，创建 `tome` 系统用户，生成带随机令牌的
`/etc/tome/tome.toml`，创建 `/var/lib/tome`，并注册、启用和启动 `tome.service`。

查看服务状态和令牌：

```sh
sudo systemctl status tome
sudo tome service status
sudo tome service token
curl http://127.0.0.1:8080/v1/health
```

默认监听 `127.0.0.1:8080`。需要 TLS 时，建议用 nginx 或 Caddy 反向代理。要修改监听地址：

```sh
sudo tome service install --listen 0.0.0.0:8080 --force
sudo tome service restart
```

`--force` 会重写配置，但保留已有的令牌、ACL、审计和 S3 设置，除非同时传入对应参数。
除 `/v1/health` 外，所有路由都需要令牌；只要监听地址可被外部访问，就必须生成令牌。

配置文件为 `/etc/tome/tome.toml`（权限 0600）：

```toml
listen = "127.0.0.1:8080"
storage = "/var/lib/tome"
token = "..."

# 可选
acl = "/etc/tome/acl"
audit = "/var/log/tome/audit.log"
audit_json = false
quota_objects = 0
quota_bytes = 0

[s3]
bucket = ""
endpoint = "s3.amazonaws.com"
region = "us-east-1"
prefix = ""
path_style = false
insecure = false
```

S3 凭据来自 `AWS_ACCESS_KEY_ID`、`AWS_SECRET_ACCESS_KEY` 和
`AWS_SESSION_TOKEN`。把它们放进 `/etc/tome/tome.env`（权限 0600）；该文件存在时
systemd 单元会自动加载。

生成的单元以 `tome` 用户运行，并启用 `ProtectSystem=strict`、`ProtectHome=true`、
`NoNewPrivileges=true`、`PrivateTmp=true`，`ReadWritePaths` 只包含存储目录和审计日志
所在目录。需要额外路径或环境变量时使用 `systemctl edit tome`。

### 升级

```sh
sudo apt update
sudo apt install --only-upgrade tome
```

安装后脚本会刷新 systemd 单元，保留配置和数据，并重启正在运行的服务，让新二进制生效。

### 卸载

```sh
sudo apt remove tome   # 停止服务，保留 /etc/tome 和 /var/lib/tome
sudo apt purge tome    # 同时删除配置、数据和 tome 用户
```

### 其他 init 系统

`tome service install` 在 Linux 上实现 systemd，在 Windows 上实现 SCM；其他平台会提示
无法自动注册。非 systemd 发行版可以用自己的进程管理器以专用用户运行
`/usr/bin/tome serve --config /etc/tome/tome.toml`，并保证存储目录可写。配置文件
和令牌与 systemd 方式相同。

## Windows

下载 `tome_<version>_windows_amd64_setup.exe`（或 `arm64`）并运行。安装程序会安装到
`Program Files\TOME`，把该目录加入系统 `PATH`，并在“应用和功能”中注册卸载项；它不会
自动注册服务。

在管理员终端中执行：

```powershell
tome service install --storage C:\ProgramData\tome\data
tome service status
tome service token
```

默认配置为 `C:\ProgramData\tome\tome.toml`，数据目录为
`C:\ProgramData\tome\data`。服务以 LocalSystem 运行，配置目录的 ACL 只允许 SYSTEM 和
Administrators 访问。启动错误和关闭信息写入 `C:\ProgramData\tome\tome.log`。需要非
回环监听时用 `--listen` 指定，并确认防火墙放行。

卸载应用前先执行 `tome service uninstall` 移除服务；加 `--purge` 可以同时删除配置和
数据。

## macOS

下载 `tome_<version>_darwin_amd64.pkg` 或 `..._arm64.pkg` 并安装。`pkgbuild` 会把
`tome` 放到 `/usr/local/bin`。macOS 没有 launchd 服务后端；请在 launchd 或其他进程
管理器中运行 `tome serve --config`。

## 更新

- Debian 和 Windows 服务安装应通过包管理器或安装程序升级。Linux 上
  `tome self-update` 默认拒绝替换由安装包管理的二进制，除非加 `--force`。
- 压缩包和安装程序安装可以使用 `tome self-update`。它会下载当前平台最新的 GitHub
  Release，校验 `checksums.txt` 后替换正在运行的二进制。Windows 上如果 TOME 位于
  `Program Files`，请从管理员终端运行；macOS 上如果 `/usr/local/bin` 不可写，请使用
  `sudo`。

```sh
tome self-update --check
tome self-update
tome self-update --prerelease   # alpha、beta 和 rc 版本
```

镜像环境可用 `TOME_UPDATE_REPO` 和 `TOME_UPDATE_API` 覆盖 GitHub 仓库和 API 地址。

## 维护 apt 源

### 生成签名密钥

在一台可信机器上执行一次。建议使用口令，并把口令和密钥一起存进 CI secrets：

```sh
gpg --batch --pinentry-mode loopback --passphrase 'choose-a-passphrase' \
  --quick-generate-key "TOME Archive <tome@brookzhang.com>" rsa4096 sign 0
```

也支持无口令密钥；此时把 `TOME_APT_GPG_PASSPHRASE` 留空即可。

查看 key id 并导出：

```sh
gpg --list-secret-keys --keyid-format=long "TOME Archive"
gpg --armor --export-secret-keys "TOME Archive" > tome-archive.asc
gpg --armor --export "TOME Archive" > tome.gpg
```

不要把 `tome-archive.asc` 提交到仓库。发布任务会把公钥 `tome.gpg` 上传到软件源旁边。

### 配置 GitHub

仓库变量：

| 变量 | 用途 |
| --- | --- |
| `TOME_APT_S3_BUCKET` | 托管软件源的 bucket |
| `TOME_APT_S3_PREFIX` | 前缀，例如 `tome` 对应 <https://apt.brookzhang.com/tome> |
| `TOME_APT_S3_ENDPOINT` | S3 兼容端点；AWS 留空 |
| `TOME_APT_S3_REGION` | 区域，默认 `us-east-1` |
| `TOME_APT_GPG_KEY_ID` | 签名密钥指纹，可选 |

仓库 secrets：

| Secret | 用途 |
| --- | --- |
| `TOME_APT_S3_ACCESS_KEY_ID` | 对象存储 Access Key |
| `TOME_APT_S3_SECRET_ACCESS_KEY` | 对象存储 Secret Key |
| `TOME_APT_GPG_PRIVATE_KEY` | `tome-archive.asc` 的内容 |
| `TOME_APT_GPG_PASSPHRASE` | 密钥口令，无口令时留空 |

`publish-apt` 任务会先下载现有前缀（旧版本因此仍可安装），再放入新的 `.deb`，重建
`Packages`，把 `Release` 签名为 `Release.gpg` 和 `InRelease`，导出 `tome.gpg`，最后用
`aws s3 sync` 同步回去。没有配置 bucket 时，该任务会把软件源保留为 workflow artifact。

Bucket 目录结构：

```text
dists/stable/InRelease
dists/stable/Release
dists/stable/Release.gpg
dists/stable/main/binary-amd64/Packages.gz
dists/stable/main/binary-arm64/Packages.gz
pool/main/t/tome/tome_<version>_amd64.deb
pool/main/t/tome/tome_<version>_arm64.deb
tome.gpg
```

### 测试软件源

```sh
docker run --rm -it ubuntu:24.04 bash
```

容器内执行：

```sh
apt update
apt install -y curl gnupg
curl -fsSL https://apt.brookzhang.com/tome/tome.gpg \
  | gpg --dearmor -o /etc/apt/keyrings/tome.gpg
echo "deb [signed-by=/etc/apt/keyrings/tome.gpg] https://apt.brookzhang.com/tome stable main" \
  > /etc/apt/sources.list.d/tome.list
apt update
apt install tome
```

## 发布产物

发布工作流会生成：

- `tome_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`）
- `tome_<version>_amd64.deb` 和 `tome_<version>_arm64.deb`
- `tome_<version>_windows_{amd64,arm64}_setup.exe`
- `tome_<version>_darwin_{amd64,arm64}.pkg`
- 供 `self-update` 使用的压缩包 `checksums.txt`
