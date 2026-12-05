package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

const (
	DefaultListen     = "127.0.0.1:8080"
	DefaultS3Endpoint = "s3.amazonaws.com"
	DefaultS3Region   = "us-east-1"
)

// Serve is the server configuration stored in a TOML file and passed to
// `tome serve --config`.
type Serve struct {
	Listen       string  `toml:"listen"`
	Storage      string  `toml:"storage"`
	Token        string  `toml:"token,omitempty"`
	ACL          string  `toml:"acl,omitempty"`
	Audit        string  `toml:"audit,omitempty"`
	AuditJSON    bool    `toml:"audit_json,omitempty"`
	QuotaObjects int64   `toml:"quota_objects,omitempty"`
	QuotaBytes   int64   `toml:"quota_bytes,omitempty"`
	S3           ServeS3 `toml:"s3,omitempty"`
}

// ServeS3 holds the S3-compatible storage settings of a Serve config.
type ServeS3 struct {
	Bucket    string `toml:"bucket,omitempty"`
	Endpoint  string `toml:"endpoint,omitempty"`
	Region    string `toml:"region,omitempty"`
	Prefix    string `toml:"prefix,omitempty"`
	PathStyle bool   `toml:"path_style,omitempty"`
	Insecure  bool   `toml:"insecure,omitempty"`
}

// DefaultServe returns the server defaults used when no config file is given.
func DefaultServe() *Serve {
	return &Serve{
		Listen: DefaultListen,
		S3: ServeS3{
			Endpoint: DefaultS3Endpoint,
			Region:   DefaultS3Region,
		},
	}
}

// LoadServe reads and validates a server config file.
func LoadServe(path string) (*Serve, error) {
	cfg := DefaultServe()
	if _, err := toml.DecodeFile(path, cfg); err != nil {
		return nil, err
	}
	if cfg.Listen == "" {
		cfg.Listen = DefaultListen
	}
	if cfg.S3.Endpoint == "" {
		cfg.S3.Endpoint = DefaultS3Endpoint
	}
	if cfg.S3.Region == "" {
		cfg.S3.Region = DefaultS3Region
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// SaveServe writes a server config atomically with owner-only permissions.
func SaveServe(path string, cfg *Serve) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".serve-*.toml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := toml.NewEncoder(tmp).Encode(cfg); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Validate checks the required server settings and limits.
func (s *Serve) Validate() error {
	if s.Listen == "" {
		return fmt.Errorf("listen must not be empty")
	}
	if s.Storage == "" {
		return fmt.Errorf("storage must not be empty")
	}
	if s.QuotaObjects < 0 || s.QuotaBytes < 0 {
		return fmt.Errorf("quota limits must not be negative")
	}
	if s.AuditJSON && s.Audit == "" {
		return fmt.Errorf("audit_json requires audit")
	}
	return nil
}
