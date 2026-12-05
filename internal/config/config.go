package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"

	"github.com/abrooka/tome/internal/chunker"
)

const (
	ModeLocal  = "local"
	ModeServer = "server"

	IndexAuto   = "auto"
	IndexStrict = "strict"
	IndexFast   = "fast"

	RemoteFile = "file"
	RemoteHTTP = "http"

	DefaultBranch = "main"

	DefaultChunkThreshold = int64(64 << 20)
	DefaultChunkSize      = int64(8 << 20)
)

// Config is the per-working-copy configuration stored in .tome/config.toml.
type Config struct {
	Mode           string `toml:"mode"`
	Branch         string `toml:"branch,omitempty"`
	PreviousBranch string `toml:"previous_branch,omitempty"`
	Remote         Remote `toml:"remote"`
	Author         Author `toml:"author"`
	Chunk          Chunk  `toml:"chunk"`
	Index          Index  `toml:"index"`
}

type Remote struct {
	Type     string `toml:"type"`
	Path     string `toml:"path,omitempty"`
	Endpoint string `toml:"endpoint,omitempty"`
	Repo     string `toml:"repo,omitempty"`
	Token    string `toml:"token,omitempty"`
}

type Author struct {
	Name  string `toml:"name"`
	Email string `toml:"email"`
}

type Chunk struct {
	Chunker   string `toml:"chunker"`
	Threshold int64  `toml:"threshold"`
	Size      int64  `toml:"size"`
}

type Index struct {
	Mode string `toml:"mode"`
}

// Default returns a config with the v1 defaults.
func Default(mode, remotePath string) *Config {
	remoteType := RemoteFile
	if mode == ModeServer {
		remoteType = RemoteHTTP
	}
	return &Config{
		Mode:   mode,
		Branch: DefaultBranch,
		Remote: Remote{
			Type: remoteType,
			Path: remotePath,
		},
		Chunk: Chunk{
			Chunker:   chunker.Fixed,
			Threshold: DefaultChunkThreshold,
			Size:      DefaultChunkSize,
		},
		Index: Index{Mode: IndexAuto},
	}
}

// Load reads and validates a config file.
func Load(path string) (*Config, error) {
	var c Config
	if _, err := toml.DecodeFile(path, &c); err != nil {
		return nil, err
	}
	if c.Chunk.Threshold == 0 {
		c.Chunk.Threshold = DefaultChunkThreshold
	}
	if c.Chunk.Size == 0 {
		c.Chunk.Size = DefaultChunkSize
	}
	if c.Chunk.Chunker == "" {
		c.Chunk.Chunker = chunker.Fixed
	}
	if c.Index.Mode == "" {
		c.Index.Mode = IndexAuto
	}
	if c.Branch == "" {
		c.Branch = DefaultBranch
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Save writes the config atomically.
func Save(path string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if err := toml.NewEncoder(tmp).Encode(c); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Validate checks mode, remote and chunk settings.
func (c *Config) Validate() error {
	switch c.Mode {
	case ModeLocal:
		if c.Remote.Type != RemoteFile {
			return fmt.Errorf("local mode requires remote.type = %q", RemoteFile)
		}
		if c.Remote.Path == "" {
			return fmt.Errorf("local mode requires remote.path")
		}
	case ModeServer:
		if c.Remote.Type != "" && c.Remote.Type != RemoteHTTP {
			return fmt.Errorf("server mode requires remote.type = %q", RemoteHTTP)
		}
		if c.Remote.Endpoint == "" {
			return fmt.Errorf("server mode requires remote.endpoint")
		}
		if c.Remote.Repo == "" {
			return fmt.Errorf("server mode requires remote.repo")
		}
		if !validRepoName(c.Remote.Repo) {
			return fmt.Errorf("invalid repository name %q", c.Remote.Repo)
		}
	default:
		return fmt.Errorf("unknown mode %q", c.Mode)
	}

	if !chunker.Valid(c.Chunk.Chunker) {
		return fmt.Errorf("unknown chunk.chunker %q", c.Chunk.Chunker)
	}
	if c.Chunk.Size <= 0 {
		return fmt.Errorf("chunk.size must be positive")
	}
	if c.Chunk.Threshold <= 0 {
		return fmt.Errorf("chunk.threshold must be positive")
	}
	if !ValidBranchName(c.Branch) {
		return fmt.Errorf("invalid branch name %q", c.Branch)
	}
	if c.PreviousBranch != "" && !ValidBranchName(c.PreviousBranch) {
		return fmt.Errorf("invalid previous branch name %q", c.PreviousBranch)
	}

	switch c.Index.Mode {
	case IndexAuto, IndexStrict, IndexFast:
	default:
		return fmt.Errorf("unknown index.mode %q", c.Index.Mode)
	}
	return nil
}

// ValidBranchName reports whether name can be used as a branch ref.
func ValidBranchName(name string) bool {
	if name == "" || name == "HEAD" || strings.HasPrefix(name, "-") || strings.Contains(name, `\`) {
		return false
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				return false
			}
		}
	}
	return true
}

// validRepoName matches the repository ids the server accepts.
func validRepoName(id string) bool {
	if id == "" || len(id) > 64 || strings.HasPrefix(id, ".") {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}
