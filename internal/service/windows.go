//go:build windows

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/serve"
)

func defaultConfigPath() string {
	return filepath.Join(programData(), "tome", "tome.toml")
}
func defaultStorage() string { return filepath.Join(programData(), "tome", "data") }
func defaultUser() string    { return "" }
func supported() bool        { return true }

func programData() string {
	if dir := os.Getenv("ProgramData"); dir != "" {
		return dir
	}
	return `C:\ProgramData`
}

func installPlatform(opts InstallOptions, _ *config.Serve) error {
	if !isElevated() {
		return errors.New("installing the service requires an elevated prompt")
	}
	binary, err := executablePath()
	if err != nil {
		return err
	}
	root := filepath.Dir(opts.ConfigPath)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(opts.Storage, 0o755); err != nil {
		return err
	}
	hardenDir(root)
	hardenDir(opts.Storage)

	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	command := windows.EscapeArg(binary) + " service run --config " + windows.EscapeArg(opts.ConfigPath)
	cfg := mgr.Config{
		DisplayName:    "TOME coordination server",
		Description:    "Serves TOME repositories over HTTP.",
		StartType:      mgr.StartAutomatic,
		BinaryPathName: command,
	}

	s, err := m.OpenService(Name)
	if err == nil {
		defer func() { _ = s.Close() }()
		if err := s.UpdateConfig(cfg); err != nil {
			return err
		}
		if !opts.Start {
			return nil
		}
		if err := s.Start(); err != nil && !isAlreadyRunning(err) {
			return err
		}
		return nil
	}
	s, err = m.CreateService(Name, binary, cfg, "service", "run", "--config", opts.ConfigPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	if !opts.Start {
		return nil
	}
	return s.Start()
}

func uninstallPlatform(purge bool, out io.Writer) error {
	if !isElevated() {
		return errors.New("removing the service requires an elevated prompt")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(Name)
	if err != nil {
		_, _ = fmt.Fprintln(out, "TOME server service is not installed")
	} else {
		_, _ = s.Control(svc.Stop)
		waitStopped(s)
		if err := s.Delete(); err != nil {
			_ = s.Close()
			return err
		}
		_ = s.Close()
		_, _ = fmt.Fprintln(out, "TOME server service removed")
	}
	if !purge {
		_, _ = fmt.Fprintf(out, "config and data kept: %s\n", filepath.Dir(defaultConfigPath()))
		return nil
	}
	root := filepath.Dir(defaultConfigPath())
	if !strings.Contains(strings.ToLower(root), "tome") {
		return fmt.Errorf("refusing to purge unexpected path %q", root)
	}
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "config and data purged")
	return nil
}

func startPlatform() error {
	s, m, err := open()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	defer func() { _ = s.Close() }()
	if err := s.Start(); err != nil && !isAlreadyRunning(err) {
		return err
	}
	return nil
}

func stopPlatform() error {
	s, m, err := open()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	defer func() { _ = s.Close() }()
	if _, err := s.Control(svc.Stop); err != nil && !isNotRunning(err) {
		return err
	}
	waitStopped(s)
	return nil
}

func restartPlatform() error {
	if err := stopPlatform(); err != nil {
		return err
	}
	return startPlatform()
}

func statusPlatform(out io.Writer) error {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseServiceHandle(manager) }()

	name, err := windows.UTF16PtrFromString(Name)
	if err != nil {
		return err
	}
	service, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		_, err = fmt.Fprintln(out, "service: not installed")
		return err
	}
	defer func() { _ = windows.CloseServiceHandle(service) }()

	var status windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(service, &status); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "service: %s\nconfig:  %s\n", stateName(svc.State(status.CurrentState)), defaultConfigPath())
	return err
}

func runPlatform(configPath string) error {
	if configPath == "" {
		configPath = defaultConfigPath()
	}
	return svc.Run(Name, &handler{configPath: configPath})
}

type handler struct {
	configPath string
}

func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	out := io.Writer(io.Discard)
	logPath := filepath.Join(filepath.Dir(h.configPath), "tome.log")
	if logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		defer func() { _ = logFile.Close() }()
		out = logFile
	}

	cfg, err := config.LoadServe(h.configPath)
	if err != nil {
		_, _ = fmt.Fprintf(out, "load config: %v\n", err)
		return true, 1
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		_, _ = fmt.Fprintf(out, "listen %s: %v\n", cfg.Listen, err)
		return true, 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		err := serve.RunListener(ctx, cfg, ln, out)
		if err != nil {
			_, _ = fmt.Fprintf(out, "server stopped: %v\n", err)
		}
		done <- err
	}()

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case request := <-requests:
			if request.Cmd == svc.Stop || request.Cmd == svc.Shutdown {
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-done:
				case <-time.After(10 * time.Second):
				}
				return false, 0
			}
		case err := <-done:
			if err != nil {
				return true, 1
			}
			return false, 0
		}
	}
}

func open() (*mgr.Service, *mgr.Mgr, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	s, err := m.OpenService(Name)
	if err != nil {
		_ = m.Disconnect()
		return nil, nil, err
	}
	return s, m, nil
}

func waitStopped(s *mgr.Service) {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		status, err := s.Query()
		if err != nil || status.State == svc.Stopped {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// hardenDir limits the token file to SYSTEM and Administrators.
func hardenDir(dir string) {
	_ = exec.Command("icacls", dir,
		"/inheritance:r",
		"/grant:r", "*S-1-5-18:(OI)(CI)F",
		"/grant:r", "*S-1-5-32-544:(OI)(CI)F").Run()
}

func isAlreadyRunning(err error) bool {
	return errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING)
}

func isNotRunning(err error) bool {
	return errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE)
}

func stateName(state svc.State) string {
	switch state {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start pending"
	case svc.StopPending:
		return "stop pending"
	case svc.Running:
		return "running"
	case svc.ContinuePending:
		return "continue pending"
	case svc.PausePending:
		return "pause pending"
	case svc.Paused:
		return "paused"
	default:
		return fmt.Sprintf("unknown (%d)", state)
	}
}
