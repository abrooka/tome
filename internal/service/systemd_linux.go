//go:build linux

package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/abrooka/tome/internal/config"
)

const (
	linuxConfigPath = "/etc/tome/tome.toml"
	linuxEnvFile    = "/etc/tome/tome.env"
	linuxStorage    = "/var/lib/tome"
	linuxUnitPath   = "/etc/systemd/system/tome.service"
	linuxUser       = "tome"
)

func defaultConfigPath() string { return linuxConfigPath }
func defaultStorage() string    { return linuxStorage }
func defaultUser() string       { return linuxUser }
func supported() bool           { return true }

func installPlatform(opts InstallOptions, cfg *config.Serve) error {
	if os.Geteuid() != 0 {
		return errors.New("installing the system service requires root; run with sudo")
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("systemctl was not found; TOME service management requires systemd")
	}
	binary, err := executablePath()
	if err != nil {
		return err
	}
	uid, gid, err := ensureUser(opts.User, cfg.Storage)
	if err != nil {
		return err
	}
	if err := prepareDir(cfg.Storage, 0o750, uid, gid); err != nil {
		return err
	}
	if err := os.Chown(opts.ConfigPath, uid, gid); err != nil {
		return fmt.Errorf("hand config to %s: %w", opts.User, err)
	}
	if cfg.Audit != "" {
		auditDir := filepath.Dir(cfg.Audit)
		if err := prepareDir(auditDir, 0o750, uid, gid); err != nil {
			return err
		}
	}

	readWrite := uniquePaths(cfg.Storage, auditDir(cfg.Audit))
	unit := SystemdUnit(binary, opts.ConfigPath, linuxEnvFile, opts.User, readWrite)
	if err := os.WriteFile(linuxUnitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", Name); err != nil {
		return err
	}
	if !opts.Start {
		return nil
	}
	if active() {
		return systemctl("restart", Name)
	}
	return systemctl("start", Name)
}

func uninstallPlatform(purge bool, out io.Writer) error {
	if os.Geteuid() != 0 {
		return errors.New("removing the system service requires root; run with sudo")
	}
	storage := defaultStorage()
	if cfg, err := config.LoadServe(defaultConfigPath()); err == nil && cfg.Storage != "" {
		storage = cfg.Storage
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = systemctl("disable", "--now", Name)
	}
	if err := os.Remove(linuxUnitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = systemctl("daemon-reload")
	}
	_, _ = fmt.Fprintln(out, "TOME server service removed")
	if !purge {
		_, _ = fmt.Fprintf(out, "config and data kept: %s, %s\n", linuxConfigPath, storage)
		return nil
	}
	if storage == "" || storage == "/" {
		return fmt.Errorf("refusing to purge unsafe storage path %q", storage)
	}
	if err := os.RemoveAll("/etc/tome"); err != nil {
		return err
	}
	if err := os.RemoveAll(storage); err != nil {
		return err
	}
	if _, err := user.Lookup(linuxUser); err == nil {
		if outBytes, err := exec.Command("userdel", linuxUser).CombinedOutput(); err != nil {
			return fmt.Errorf("userdel %s: %w: %s", linuxUser, err, strings.TrimSpace(string(outBytes)))
		}
	}
	_, _ = fmt.Fprintln(out, "config, data and service user purged")
	return nil
}

func startPlatform() error { return systemctl("start", Name) }
func stopPlatform() error  { return systemctl("stop", Name) }
func restartPlatform() error {
	return systemctl("restart", Name)
}

func statusPlatform(out io.Writer) error {
	state := "unknown"
	if _, err := exec.LookPath("systemctl"); err == nil {
		state = "inactive"
		if output, err := exec.Command("systemctl", "is-active", Name).Output(); err == nil {
			state = strings.TrimSpace(string(output))
		}
	}
	_, err := fmt.Fprintf(out, "service: %s\nunit:    %s\nconfig:  %s\nstorage: %s\n",
		state, linuxUnitPath, linuxConfigPath, storageFromConfig())
	return err
}

func runPlatform(string) error { return ErrUnsupported }

func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

func ensureUser(name, home string) (int, int, error) {
	if name == "" {
		return -1, -1, nil
	}
	u, err := user.Lookup(name)
	if err == nil {
		uid, err := strconv.Atoi(u.Uid)
		if err != nil {
			return 0, 0, err
		}
		gid, err := strconv.Atoi(u.Gid)
		if err != nil {
			return 0, 0, err
		}
		return uid, gid, nil
	}
	cmd := exec.Command("useradd",
		"--system", "--home-dir", home, "--shell", "/usr/sbin/nologin", "--user-group", name)
	if output, err := cmd.CombinedOutput(); err != nil {
		return 0, 0, fmt.Errorf("create service user %s: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	u, err = user.Lookup(name)
	if err != nil {
		return 0, 0, err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, 0, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return 0, 0, err
	}
	return uid, gid, nil
}

func prepareDir(path string, mode os.FileMode, uid, gid int) error {
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	if uid < 0 || gid < 0 {
		return nil
	}
	return os.Chown(path, uid, gid)
}

func auditDir(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Dir(path)
}

func uniquePaths(paths ...string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func storageFromConfig() string {
	cfg, err := config.LoadServe(linuxConfigPath)
	if err != nil || cfg.Storage == "" {
		return linuxStorage
	}
	return cfg.Storage
}

func systemctl(args ...string) error {
	output, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}

func active() bool {
	return exec.Command("systemctl", "is-active", "--quiet", Name).Run() == nil
}
