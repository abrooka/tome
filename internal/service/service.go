// Package service installs and controls the TOME server as a system service.
package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/abrooka/tome/internal/config"
)

// Name is the service name registered with systemd and the Windows SCM.
const Name = "tome"

// ErrUnsupported reports that the current platform has no service backend.
var ErrUnsupported = errors.New("service management is not supported on this platform")

// InstallOptions describes a service installation.
type InstallOptions struct {
	ConfigPath string
	Storage    string
	Listen     string
	Token      string
	User       string
	Start      bool
	Force      bool
	Package    bool
	Out        io.Writer
}

// Install writes a server config when one does not exist yet and registers the
// platform service. Existing configuration is reused unless Force is set, so
// package upgrades keep the token and data directory.
func Install(opts InstallOptions) error {
	if !supported() {
		return ErrUnsupported
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.ConfigPath == "" {
		opts.ConfigPath = defaultConfigPath()
	}
	if opts.User == "" {
		opts.User = defaultUser()
	}

	cfg, created, err := resolveConfig(opts)
	if err != nil {
		return err
	}
	if err := installPlatform(opts, cfg); err != nil {
		return err
	}
	printSummary(opts, cfg, created)
	return nil
}

// Uninstall stops and removes the service. Purge also removes the config,
// storage directory and service user.
func Uninstall(purge bool, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	return uninstallPlatform(purge, out)
}

// Start starts the installed service.
func Start() error { return startPlatform() }

// Stop stops the installed service.
func Stop() error { return stopPlatform() }

// Restart restarts the installed service.
func Restart() error { return restartPlatform() }

// Status writes the current service state.
func Status(out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	return statusPlatform(out)
}

// Token prints the token from the default server config.
func Token(out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	cfg, err := config.LoadServe(defaultConfigPath())
	if err != nil {
		return err
	}
	if cfg.Token == "" {
		_, err = fmt.Fprintln(out, "no token configured")
		return err
	}
	_, err = fmt.Fprintln(out, cfg.Token)
	return err
}

// Run hosts the service loop on platforms with a service manager.
func Run(configPath string) error { return runPlatform(configPath) }

// NewToken returns a 32-byte random token in hex.
func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func resolveConfig(opts InstallOptions) (*config.Serve, bool, error) {
	cfg := config.DefaultServe()
	_, statErr := os.Stat(opts.ConfigPath)
	exists := statErr == nil
	if exists {
		loaded, err := config.LoadServe(opts.ConfigPath)
		if err != nil {
			return nil, false, err
		}
		cfg = loaded
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, false, statErr
	}

	if exists && !opts.Force {
		return cfg, false, nil
	}
	// Flags only override the values the user set, so --force can change the
	// listen address while keeping the token, ACL and S3 settings.
	if opts.Listen != "" {
		cfg.Listen = opts.Listen
	}
	if cfg.Listen == "" {
		cfg.Listen = config.DefaultListen
	}
	if opts.Storage != "" {
		cfg.Storage = opts.Storage
	}
	if cfg.Storage == "" {
		cfg.Storage = defaultStorage()
	}
	if opts.Token != "" {
		cfg.Token = opts.Token
	}
	if cfg.Token == "" {
		token, err := NewToken()
		if err != nil {
			return nil, false, err
		}
		cfg.Token = token
	}
	if err := config.SaveServe(opts.ConfigPath, cfg); err != nil {
		return nil, false, err
	}
	return cfg, true, nil
}

func printSummary(opts InstallOptions, cfg *config.Serve, created bool) {
	if !created {
		fmt.Fprintf(opts.Out, "TOME server service installed using existing config %s\n", opts.ConfigPath)
	} else {
		fmt.Fprintf(opts.Out, "TOME server service installed\n  config:  %s\n  storage: %s\n  listen:  %s\n",
			opts.ConfigPath, cfg.Storage, cfg.Listen)
		if cfg.Token != "" {
			if opts.Package || !isTerminal(opts.Out) {
				fmt.Fprintf(opts.Out, "  token:   stored in %s (run 'tome service token' as root)\n", opts.ConfigPath)
			} else {
				fmt.Fprintf(opts.Out, "  token:   %s\n", cfg.Token)
			}
		}
	}
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
