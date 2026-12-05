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
	"time"

	"github.com/spf13/cobra"

	"github.com/abrooka/tome/internal/config"
	"github.com/abrooka/tome/internal/db"
)

func newInitCmd() *cobra.Command {
	var mode string
	var remote string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a repository in the current directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			worktree, err := os.Getwd()
			if err != nil {
				return err
			}
			return runInit(cmd.Context(), cmd.OutOrStdout(), worktree, mode, remote)
		},
	}

	cmd.Flags().StringVar(&mode, "mode", config.ModeLocal, "operating mode: local or server")
	cmd.Flags().StringVar(&remote, "remote", "", "remote path (local mode)")

	return cmd
}

func runInit(ctx context.Context, out io.Writer, worktree, mode, remote string) error {
	switch mode {
	case config.ModeLocal:
	case config.ModeServer:
		return errors.New("server mode is not implemented yet")
	default:
		return fmt.Errorf("unknown mode %q", mode)
	}

	if remote == "" {
		return errors.New("--remote is required in local mode")
	}
	remoteAbs, err := filepath.Abs(remote)
	if err != nil {
		return err
	}

	tomeDir := filepath.Join(worktree, ".tome")
	configPath := filepath.Join(tomeDir, "config.toml")
	if _, err := os.Stat(configPath); err == nil {
		return fmt.Errorf("already initialized: %s", tomeDir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	repoID, err := newRepoID()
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

	cfg := config.Default(mode, remoteAbs)
	cfg.Author.Name = defaultAuthorName()
	if err := config.Save(configPath, cfg); err != nil {
		return err
	}

	repoPath := filepath.Join(remoteAbs, "_meta", "repo.db")
	repoDB, err := db.Open(repoPath)
	if err != nil {
		return err
	}
	defer func() { _ = repoDB.Close() }()

	if err := db.Migrate(ctx, repoDB); err != nil {
		return err
	}
	if err := db.InitRepo(ctx, repoDB, db.RepoOptions{
		RepoID:         repoID,
		Chunker:        "fixed",
		ChunkThreshold: cfg.Chunk.Threshold,
		ChunkSize:      cfg.Chunk.Size,
		FormatVersion:  1,
		CreatedAtNS:    nowNS(),
	}); err != nil {
		return err
	}

	workDB, err := db.Open(filepath.Join(tomeDir, "meta.db"))
	if err != nil {
		return err
	}
	defer func() { _ = workDB.Close() }()
	if err := db.Migrate(ctx, workDB); err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "Initialized TOME repository\n  work tree: %s\n  metadata:  %s\n  working:   %s\n",
		worktree, repoPath, filepath.Join(tomeDir, "meta.db"))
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
