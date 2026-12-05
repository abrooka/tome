# Deployment Guide

TOME ships as one static binary: `tome` is both the client and the
coordination server. Every release publishes archives, a Debian package, a
Windows installer and a macOS package.

## Linux servers

### Install from the apt repository

The repository lives at <https://apt.brookzhang.com/tome> and is signed by the
TOME archive key. Add it once:

```sh
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://apt.brookzhang.com/tome/tome.gpg \
  | sudo gpg --dearmor -o /etc/apt/keyrings/tome.gpg
echo "deb [signed-by=/etc/apt/keyrings/tome.gpg] https://apt.brookzhang.com/tome stable main" \
  | sudo tee /etc/apt/sources.list.d/tome.list
sudo apt update
sudo apt install tome
```

The package installs `/usr/bin/tome`, creates the `tome` system user, writes
`/etc/tome/tome.toml` with a random bearer token, creates `/var/lib/tome`, and
registers, enables and starts `tome.service`.

Check the service and read the token:

```sh
sudo systemctl status tome
sudo tome service status
sudo tome service token
curl http://127.0.0.1:8080/v1/health
```

The default listen address is `127.0.0.1:8080`. Put a reverse proxy such as
nginx or Caddy in front of it for TLS. To change the listener:

```sh
sudo tome service install --listen 0.0.0.0:8080 --force
sudo tome service restart
```

`--force` rewrites the configuration while keeping the existing token, ACL,
audit and S3 settings unless those flags are passed too. The server never
requires a token for `/v1/health`, but every other route does, so generate one
for any reachable listener.

The configuration file is `/etc/tome/tome.toml` (mode 0600):

```toml
listen = "127.0.0.1:8080"
storage = "/var/lib/tome"
token = "..."

# optional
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

S3 credentials come from `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and
`AWS_SESSION_TOKEN`. Put them in `/etc/tome/tome.env` (mode 0600); the unit
loads that file when it exists.

The generated unit runs as the `tome` user with `ProtectSystem=strict`,
`ProtectHome=true`, `NoNewPrivileges=true`, `PrivateTmp=true` and
`ReadWritePaths` limited to the storage directory and the audit log directory.
Use `systemctl edit tome` for extra paths or environment variables.

### Upgrade

```sh
sudo apt update
sudo apt install --only-upgrade tome
```

The post-install script refreshes the unit, keeps the configuration and data,
and restarts a running service so the new binary takes over.

### Uninstall

```sh
sudo apt remove tome   # stops the service; keeps /etc/tome and /var/lib/tome
sudo apt purge tome    # also deletes config, data and the tome user
```

### Other init systems

`tome service install` implements systemd on Linux and the Windows SCM; other
platforms report that automatic registration is unavailable. On a
non-systemd distribution, run `/usr/bin/tome serve --config
/etc/tome/tome.toml` under your supervisor as a dedicated user, with a
writeable storage directory. The same configuration file and token work.

## Windows

Download `tome_<version>_windows_amd64_setup.exe` (or `arm64`) and run it. The
installer installs to `Program Files\TOME`, adds that directory to the machine
`PATH`, and registers an uninstaller in Apps & features. It does not register
a service.

Run the service commands from an elevated prompt:

```powershell
tome service install --storage C:\ProgramData\tome\data
tome service status
tome service token
```

Defaults are `C:\ProgramData\tome\tome.toml` and
`C:\ProgramData\tome\data`. The service runs as LocalSystem, and the
configuration directory is restricted to SYSTEM and Administrators. Startup
errors and shutdown messages go to `C:\ProgramData\tome\tome.log`. Configure
a listener other than loopback with `--listen` and check that the firewall
allows it.

Before uninstalling the application, remove the service with `tome service
uninstall`; add `--purge` to delete the configuration and data as well.

## macOS

Download `tome_<version>_darwin_amd64.pkg` or `..._arm64.pkg` and install it.
`pkgbuild` places `tome` in `/usr/local/bin`. There is no launchd service
backend; run `tome serve --config` under launchd or another supervisor.

## Updates

- Debian and Windows service installs should be upgraded with their package
  manager or installer. On Linux, `tome self-update` refuses to replace a
  package-owned binary unless `--force` is passed.
- Archives and installer installs can use `tome self-update`. It downloads the
  latest matching GitHub release for the current platform, verifies
  `checksums.txt`, and replaces the running binary. On Windows, run it from an
  elevated prompt when TOME is under `Program Files`; on macOS, use `sudo` when
  `/usr/local/bin` is not writable.

```sh
tome self-update --check
tome self-update
tome self-update --prerelease   # alpha, beta and rc releases
```

`TOME_UPDATE_REPO` and `TOME_UPDATE_API` override the GitHub repository and API
base for mirrors.

## Maintaining the apt repository

### Create a signing key

Run this once on a trusted machine. Use a passphrase and store it with the key
in the CI secrets:

```sh
gpg --batch --pinentry-mode loopback --passphrase 'choose-a-passphrase' \
  --quick-generate-key "TOME Archive <tome@brookzhang.com>" rsa4096 sign 0
```

A key without a passphrase is also supported; pass an empty
`TOME_APT_GPG_PASSPHRASE` in that case.

Find the key id and export the material:

```sh
gpg --list-secret-keys --keyid-format=long "TOME Archive"
gpg --armor --export-secret-keys "TOME Archive" > tome-archive.asc
gpg --armor --export "TOME Archive" > tome.gpg
```

Keep `tome-archive.asc` out of the repository. The release job uploads
`tome.gpg`, the public key, next to the repository.

### Configure GitHub

Repository variables:

| Variable | Purpose |
| --- | --- |
| `TOME_APT_S3_BUCKET` | bucket hosting the repository |
| `TOME_APT_S3_PREFIX` | prefix, for example `tome` for <https://apt.brookzhang.com/tome> |
| `TOME_APT_S3_ENDPOINT` | S3-compatible endpoint; empty for AWS |
| `TOME_APT_S3_REGION` | region, default `us-east-1` |
| `TOME_APT_GPG_KEY_ID` | signing key fingerprint, optional |

Repository secrets:

| Secret | Purpose |
| --- | --- |
| `TOME_APT_S3_ACCESS_KEY_ID` | object storage access key |
| `TOME_APT_S3_SECRET_ACCESS_KEY` | object storage secret key |
| `TOME_APT_GPG_PRIVATE_KEY` | contents of `tome-archive.asc` |
| `TOME_APT_GPG_PASSPHRASE` | key passphrase, empty when unprotected |

The `publish-apt` job downloads the existing prefix first, so older versions
stay installable, then adds the new `.deb` files, rebuilds `Packages`, signs
`Release` into `Release.gpg` and `InRelease`, exports `tome.gpg`, and syncs the
result back with `aws s3 sync`. When no bucket is configured, the job keeps the
repository as a workflow artifact instead.

Bucket layout:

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

### Test the repository

```sh
docker run --rm -it ubuntu:24.04 bash
```

Inside the container:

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

## Release artifacts

The release workflow builds:

- `tome_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows)
- `tome_<version>_amd64.deb` and `tome_<version>_arm64.deb`
- `tome_<version>_windows_{amd64,arm64}_setup.exe`
- `tome_<version>_darwin_{amd64,arm64}.pkg`
- `checksums.txt` for the archives, used by `self-update`
