package service

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/abrooka/tome/internal/config"
)

func TestSystemdUnit(t *testing.T) {
	unit := SystemdUnit("/usr/bin/tome", "/etc/tome/tome.toml", "/etc/tome/tome.env", "tome", []string{"/var/lib/tome", "/var/log/tome"})
	for _, want := range []string{
		"User=tome",
		`ExecStart="/usr/bin/tome" serve --config "/etc/tome/tome.toml"`,
		"EnvironmentFile=-/etc/tome/tome.env",
		`ReadWritePaths="/var/lib/tome"`,
		`ReadWritePaths="/var/log/tome"`,
		"Restart=on-failure",
		"WantedBy=multi-user.target",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit does not contain %q:\n%s", want, unit)
		}
	}
}

func TestNewToken(t *testing.T) {
	first, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 {
		t.Fatalf("token length = %d, want 64", len(first))
	}
	if first == second {
		t.Fatal("two tokens are identical")
	}
}

func TestResolveConfigKeepsToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tome.toml")
	storage := filepath.Join(dir, "data")
	original := &config.Serve{Listen: config.DefaultListen, Storage: storage, Token: "secret"}
	if err := config.SaveServe(path, original); err != nil {
		t.Fatal(err)
	}

	cfg, created, err := resolveConfig(InstallOptions{
		ConfigPath: path,
		Listen:     "0.0.0.0:8080",
		Force:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("force rewrite reported created = false")
	}
	if cfg.Listen != "0.0.0.0:8080" {
		t.Fatalf("listen = %q, want 0.0.0.0:8080", cfg.Listen)
	}
	if cfg.Token != "secret" {
		t.Fatalf("token = %q, want the existing token", cfg.Token)
	}
	if cfg.Storage != storage {
		t.Fatalf("storage = %q, want %q", cfg.Storage, storage)
	}
}
