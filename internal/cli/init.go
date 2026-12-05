package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/chunker"
	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
	"github.com/abrooka/tome/internal/version"
)

type initOptions struct {
	mode     string
	remote   string
	endpoint string
	repo     string
	token    string
	chunker  string
}

func newInitCmd() *cobra.Command {
	var opts initOptions

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a repository in the current directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runInit(cmd.Context(), cmd.OutOrStdout(), worktree, opts)
		},
	}

	cmd.Flags().StringVar(&opts.mode, "mode", config.ModeLocal, "operating mode: local or server")
	cmd.Flags().StringVar(&opts.remote, "remote", "", "remote path (local mode)")
	cmd.Flags().StringVar(&opts.endpoint, "endpoint", "", "server URL (server mode)")
	cmd.Flags().StringVar(&opts.repo, "repo", "", "repository name on the server (server mode)")
	cmd.Flags().StringVar(&opts.token, "token", "", "bearer token sent to the server (server mode)")
	cmd.Flags().StringVar(&opts.chunker, "chunker", chunker.Fixed, "chunking algorithm: fixed or fastcdc")

	return cmd
}

func runInit(ctx context.Context, out io.Writer, worktree string, opts initOptions) error {
	tomeDir := filepath.Join(worktree, ".tome")
	configPath := filepath.Join(tomeDir, "config.toml")
	if _, err := os.Stat(configPath); err == nil {
		return fmt.Errorf("already initialized: %s", tomeDir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	var cfg *config.Config
	var repoDBPath string

	switch opts.mode {
	case config.ModeLocal:
		if opts.remote == "" {
			return errors.New("--remote is required in local mode")
		}
		remoteAbs, err := filepath.Abs(opts.remote)
		if err != nil {
			return err
		}
		for _, dir := range []string{
			tomeDir,
			filepath.Join(tomeDir, "objects"),
			filepath.Join(tomeDir, "tmp"),
			filepath.Join(remoteAbs, "_meta"),
			filepath.Join(remoteAbs, "objects"),
			filepath.Join(remoteAbs, "objects", "tmp"),
		} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		cfg = config.Default(opts.mode, remoteAbs)
		repoDBPath = filepath.Join(remoteAbs, "_meta", "repo.db")
	case config.ModeServer:
		if opts.endpoint == "" {
			return errors.New("--endpoint is required in server mode")
		}
		if opts.repo == "" {
			return errors.New("--repo is required in server mode")
		}
		for _, dir := range []string{
			tomeDir,
			filepath.Join(tomeDir, "objects"),
			filepath.Join(tomeDir, "tmp"),
		} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		cfg = config.Default(opts.mode, "")
		cfg.Remote.Endpoint = opts.endpoint
		cfg.Remote.Repo = opts.repo
		cfg.Remote.Token = opts.token
		repoDBPath = filepath.Join(tomeDir, "repo.db")
	default:
		return fmt.Errorf("unknown mode %q", opts.mode)
	}

	cfg.Author.Name = defaultAuthorName()
	if opts.chunker == "" {
		opts.chunker = chunker.Fixed
	}
	cfg.Chunk.Chunker = opts.chunker
	if err := config.Save(configPath, cfg); err != nil {
		return err
	}

	repoDB, err := db.Open(repoDBPath)
	if err != nil {
		return err
	}
	defer func() { _ = repoDB.Close() }()

	if err := db.Migrate(ctx, repoDB); err != nil {
		return err
	}
	if opts.mode == config.ModeLocal {
		repoID, err := newRepoID()
		if err != nil {
			return err
		}
		if err := db.InitRepo(ctx, repoDB, db.RepoOptions{
			RepoID:         repoID,
			Chunker:        cfg.Chunk.Chunker,
			ChunkThreshold: cfg.Chunk.Threshold,
			ChunkSize:      cfg.Chunk.Size,
			FormatVersion:  version.Format,
			CreatedAtNS:    nowNS(),
		}); err != nil {
			return err
		}
	}

	workDB, err := db.Open(filepath.Join(tomeDir, "meta.db"))
	if err != nil {
		return err
	}
	defer func() { _ = workDB.Close() }()
	if err := db.Migrate(ctx, workDB); err != nil {
		return err
	}

	if opts.mode == config.ModeServer {
		_, err = fmt.Fprintf(out, "Initialized TOME repository\n  work tree: %s\n  remote:    %s/%s\n  metadata:  %s\n  working:   %s\n",
			worktree, strings.TrimRight(opts.endpoint, "/"), opts.repo,
			repoDBPath, filepath.Join(tomeDir, "meta.db"))
		return err
	}
	_, err = fmt.Fprintf(out, "Initialized TOME repository\n  work tree: %s\n  metadata:  %s\n  working:   %s\n",
		worktree, repoDBPath, filepath.Join(tomeDir, "meta.db"))
	return err
}

func newRepoID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func defaultAuthorName() string {
	if name := os.Getenv("USERNAME"); name != "" {
		return name
	}
	return os.Getenv("USER")
}

func nowNS() int64 {
	return time.Now().UnixNano()
}
