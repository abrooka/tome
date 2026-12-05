// Package worktree scans the user's working directory into portable path
// entries.
package worktree

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/abrooka/tome/internal/fsinfo"
	"github.com/abrooka/tome/internal/ignore"
	"github.com/abrooka/tome/internal/meta"
)

// File is one regular file found under the work tree.
type File struct {
	Path     string // NFC, slash-separated, relative to the root
	PathFold string // NFC case-folded path used for collision checks
	Size     int64
	Mode     uint32
	MTimeNS  int64
	CTimeNS  int64
	FileID   string
}

// Scan walks root and returns its regular files sorted by path. The root
// .tome directory is skipped, as are paths matched by ign. Symlinks and other
// non-regular files are reported as errors instead of being followed.
func Scan(root string, ign *ignore.Matcher) ([]File, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	tomeDir := filepath.Join(abs, ".tome")

	var files []File
	folds := make(map[string]string)

	err = filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == tomeDir {
				return fs.SkipDir
			}
			if p != abs && ign != nil {
				rel, err := filepath.Rel(abs, p)
				if err != nil {
					return err
				}
				if ign.Match(filepath.ToSlash(rel), true) {
					return fs.SkipDir
				}
			}
			return nil
		}

		rel, err := filepath.Rel(abs, p)
		if err != nil {
			return err
		}
		path := NormalizePath(filepath.ToSlash(rel))
		if ign != nil && ign.Match(path, false) {
			return nil
		}
		if !meta.ValidPath(path) {
			return fmt.Errorf("invalid path %q", path)
		}
		if runtime.GOOS == "windows" {
			if err := checkWindowsPath(path); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink %q is not supported", path)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%q is not a regular file", path)
		}

		fold := FoldPath(path)
		if other, ok := folds[fold]; ok {
			return fmt.Errorf("paths %q and %q collide on case-insensitive filesystems", other, path)
		}
		folds[fold] = path

		info, err := fsinfo.Stat(p)
		if err != nil {
			return err
		}
		mode := info.Mode
		if runtime.GOOS == "windows" {
			mode = NormalizeMode(mode)
		}

		files = append(files, File{
			Path:     path,
			PathFold: fold,
			Size:     info.Size,
			Mode:     mode,
			MTimeNS:  info.MTimeNS,
			CTimeNS:  info.CTimeNS,
			FileID:   info.FileID,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// NormalizeMode maps platform permissions to the portable mode recorded in
// manifests. Windows only exposes a read-only flag, so files map to 0644 or
// 0444 instead of Go's synthetic 0666.
func NormalizeMode(mode uint32) uint32 {
	if mode&0o200 != 0 {
		return 0o644
	}
	return 0o444
}

func checkWindowsPath(path string) error {
	for _, seg := range strings.Split(path, "/") {
		for _, r := range seg {
			if r < 0x20 || strings.ContainsRune(`<>:"|?*`, r) {
				return fmt.Errorf("character %q is not allowed in Windows paths", r)
			}
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return fmt.Errorf("segment %q ends with a dot or space", seg)
		}
		base := strings.ToUpper(strings.TrimSuffix(seg, filepath.Ext(seg)))
		switch base {
		case "CON", "PRN", "AUX", "NUL":
			return fmt.Errorf("segment %q is a reserved Windows name", seg)
		}
		if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
			if base[3] >= '1' && base[3] <= '9' {
				return fmt.Errorf("segment %q is a reserved Windows name", seg)
			}
		}
	}
	return nil
}
