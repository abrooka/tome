// Package update implements `tome self-update` against GitHub releases.
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultRepo is the GitHub repository that publishes TOME releases.
const DefaultRepo = "abrooka/tome"

// Asset is one downloadable release artifact.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Release is the subset of the GitHub release document used here.
type Release struct {
	TagName    string  `json:"tag_name"`
	Name       string  `json:"name"`
	Prerelease bool    `json:"prerelease"`
	Draft      bool    `json:"draft"`
	Assets     []Asset `json:"assets"`
}

// Options controls release lookup and binary replacement.
type Options struct {
	Repo       string
	Prerelease bool
	Current    string
	GOOS       string
	GOARCH     string
	APIBase    string
	Client     *http.Client
	Target     string
	Force      bool
}

func (o *Options) normalize() {
	if o.Repo == "" {
		o.Repo = DefaultRepo
	}
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.GOARCH == "" {
		o.GOARCH = runtime.GOARCH
	}
	if o.APIBase == "" {
		o.APIBase = "https://api.github.com"
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 10 * time.Minute}
	}
}

// Latest returns the newest matching release.
func Latest(ctx context.Context, opts Options) (*Release, error) {
	opts.normalize()
	url := fmt.Sprintf("%s/repos/%s/releases?per_page=20", strings.TrimRight(opts.APIBase, "/"), opts.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tome/"+opts.Current)
	resp, err := opts.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("look up releases: %s", resp.Status)
	}
	var releases []Release
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, err
	}
	for i := range releases {
		release := &releases[i]
		if release.Draft {
			continue
		}
		if release.Prerelease && !opts.Prerelease {
			continue
		}
		return release, nil
	}
	return nil, errors.New("no matching release found")
}

// AssetName returns the archive published for a version and platform.
func AssetName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("tome_%s_%s_%s%s", version, goos, goarch, ext)
}

// Version returns the tag without its leading v.
func (r *Release) Version() string {
	return strings.TrimPrefix(r.TagName, "v")
}

// Install downloads the release archive for opts, verifies its checksum and
// replaces the target executable.
func Install(ctx context.Context, opts Options, release *Release) error {
	opts.normalize()
	if opts.Target == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		opts.Target, err = filepath.EvalSymlinks(exe)
		if err != nil {
			return err
		}
	}

	name := AssetName(release.Version(), opts.GOOS, opts.GOARCH)
	archive, ok := findAsset(release.Assets, name)
	if !ok {
		return fmt.Errorf("release %s has no asset %s", release.TagName, name)
	}
	checksums, ok := findAsset(release.Assets, "checksums.txt")
	if !ok {
		return fmt.Errorf("release %s has no checksums.txt", release.TagName)
	}
	expected, err := checksumFor(ctx, opts.Client, checksums.URL, name)
	if err != nil {
		return err
	}

	dir := filepath.Dir(opts.Target)
	download, err := os.CreateTemp(dir, ".tome-update-*")
	if err != nil {
		return err
	}
	downloadName := download.Name()
	defer func() { _ = os.Remove(downloadName) }()

	if err := fetch(ctx, opts.Client, archive.URL, download, expected); err != nil {
		_ = download.Close()
		return err
	}
	if err := download.Close(); err != nil {
		return err
	}

	staged, err := os.CreateTemp(dir, ".tome-new-*")
	if err != nil {
		return err
	}
	stagedName := staged.Name()
	defer func() { _ = os.Remove(stagedName) }()
	if err := staged.Close(); err != nil {
		return err
	}
	binaryName := "tome"
	if opts.GOOS == "windows" {
		binaryName = "tome.exe"
	}
	if err := extract(downloadName, opts.GOOS == "windows", binaryName, stagedName); err != nil {
		return err
	}
	if err := os.Chmod(stagedName, 0o755); err != nil {
		return err
	}
	return replace(stagedName, opts.Target)
}

// PackageManager reports the package manager that owns exe, if any.
func PackageManager(exe string) string {
	switch runtime.GOOS {
	case "linux":
		if fileExists("/var/lib/dpkg/info/tome.list") {
			return "dpkg"
		}
		if fileExists("/var/lib/rpm") {
			if output, err := exec.Command("rpm", "-qf", exe).Output(); err == nil &&
				strings.Contains(string(output), "tome") {
				return "rpm"
			}
		}
	}
	return ""
}

func checksumFor(ctx context.Context, client *http.Client, url, asset string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download checksums: %s", resp.Status)
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksums.txt has no entry for %s", asset)
}

func fetch(ctx context.Context, client *http.Client, url string, dest *os.File, expected string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download archive: %s", resp.Status)
	}
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dest, hash), resp.Body); err != nil {
		return err
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != expected {
		return fmt.Errorf("checksum mismatch: expected %s, got %s", expected, actual)
	}
	return nil
}

func extract(archive string, zipArchive bool, binaryName, dest string) error {
	if zipArchive {
		return extractZip(archive, binaryName, dest)
	}
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return extractTarGz(file, binaryName, dest)
}

func extractTarGz(r io.Reader, binaryName, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("archive has no %s", binaryName)
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg || path.Base(header.Name) != binaryName {
			continue
		}
		return writeEntry(dest, tr)
	}
}

func extractZip(archive, binaryName, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer func() { _ = zr.Close() }()
	for _, file := range zr.File {
		if file.FileInfo().IsDir() || path.Base(file.Name) != binaryName {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return err
		}
		defer func() { _ = rc.Close() }()
		return writeEntry(dest, rc)
	}
	return fmt.Errorf("archive has no %s", binaryName)
}

func writeEntry(dest string, r io.Reader) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func replace(staged, target string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(staged, target)
	}
	backup := target + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	if err := os.Rename(staged, target); err != nil {
		_ = os.Rename(backup, target)
		return err
	}
	_ = os.Remove(backup)
	return nil
}

func findAsset(assets []Asset, name string) (Asset, bool) {
	for _, asset := range assets {
		if asset.Name == name {
			return asset, true
		}
	}
	return Asset{}, false
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
