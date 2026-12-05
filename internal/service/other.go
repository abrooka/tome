//go:build !linux && !windows

package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/abrooka/tome/internal/config"
)

func defaultConfigPath() string { return "/usr/local/etc/tome/tome.toml" }
func defaultStorage() string    { return "/usr/local/var/tome" }
func defaultUser() string       { return "" }
func supported() bool           { return false }

func installPlatform(InstallOptions, *config.Serve) error {
	return errors.New("automatic service registration is only implemented for Linux (systemd) and Windows; run 'tome serve --config' under your init system")
}

func uninstallPlatform(bool, io.Writer) error { return ErrUnsupported }
func startPlatform() error                    { return ErrUnsupported }
func stopPlatform() error                     { return ErrUnsupported }
func restartPlatform() error                  { return ErrUnsupported }
func statusPlatform(io.Writer) error          { return ErrUnsupported }
func runPlatform(string) error                { return ErrUnsupported }

func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
