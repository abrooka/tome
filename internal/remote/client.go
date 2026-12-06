// Package remote is the client for the coordination server HTTP API.
package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/abrooka/tome/internal/wire"
)

var (
	ErrRefNotFound    = errors.New("remote branch not found")
	ErrObjectNotFound = errors.New("remote object not found")
	ErrConflict       = errors.New("remote branch moved")
)

// Error is a non-success response from the server.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("server returned %d: %s", e.Status, e.Message)
}

// Ref is a branch pointer on the server.
type Ref struct {
	Name   string
	Commit string
	Rev    int64
}

// Client talks to one repository on a coordination server.
type Client struct {
	baseURL string
	repo    string
	token   string
	client  *http.Client
}

// New returns a client for endpoint. Repo must match the server's repository
// id. A non-empty token is sent as a bearer token.
func New(endpoint, repo, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(endpoint, "/"),
		repo:    repo,
		token:   token,
		client:  http.DefaultClient,
	}
}

func (c *Client) repoURL(suffix string) string {
	return c.baseURL + "/v1/repos/" + url.PathEscape(c.repo) + suffix
}

func refPath(branch string) string {
	parts := strings.Split(branch, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "/refs/" + strings.Join(parts, "/")
}

func (c *Client) do(ctx context.Context, method, target string, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if body != nil && size >= 0 {
		req.ContentLength = size
		if size == 0 {
			// net/http treats a non-nil body with ContentLength 0 as having
			// unknown length and switches to chunked encoding, which servers
			// that require Content-Length reject. NoBody keeps length 0.
			req.Body = http.NoBody
		}
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	return c.client.Do(req)
}

func decodeRef(resp *http.Response) (Ref, error) {
	var body struct {
		Name   string `json:"name"`
		Commit string `json:"commit"`
		Rev    int64  `json:"rev"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Ref{}, err
	}
	return Ref{Name: body.Name, Commit: body.Commit, Rev: body.Rev}, nil
}

// Branch is a remote branch head.
type Branch struct {
	Name   string `json:"name"`
	Commit string `json:"commit"`
	Rev    int64  `json:"rev"`
}

// ListBranches returns every branch of the client's repository.
func (c *Client) ListBranches(ctx context.Context) ([]Branch, error) {
	resp, err := c.do(ctx, http.MethodGet, c.repoURL("/refs"), nil, -1)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return nil, err
	}
	var body struct {
		Branches []Branch `json:"branches"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Branches, nil
}

// GetRef returns the remote branch head. A missing branch yields
// ErrRefNotFound.
func (c *Client) GetRef(ctx context.Context, branch string) (Ref, error) {
	resp, err := c.do(ctx, http.MethodGet, c.repoURL(refPath(branch)), nil, -1)
	if err != nil {
		return Ref{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		drain(resp.Body)
		return Ref{}, ErrRefNotFound
	}
	if err := checkStatus(resp); err != nil {
		return Ref{}, err
	}
	return decodeRef(resp)
}

// PutRef compare-and-swaps the remote branch to commit. expectedRev 0 creates
// the branch. A refused swap yields ErrConflict.
func (c *Client) PutRef(ctx context.Context, branch, commit string, expectedRev int64) (Ref, error) {
	body, err := json.Marshal(map[string]any{"commit": commit, "expected_rev": expectedRev})
	if err != nil {
		return Ref{}, err
	}
	resp, err := c.do(ctx, http.MethodPut, c.repoURL(refPath(branch)), bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return Ref{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusConflict {
		drain(resp.Body)
		return Ref{}, ErrConflict
	}
	if err := checkStatus(resp); err != nil {
		return Ref{}, err
	}
	return decodeRef(resp)
}

// GetCommit downloads the bundle for a commit. A missing commit yields an
// *Error with status 404.
func (c *Client) GetCommit(ctx context.Context, hash string) (wire.Bundle, error) {
	resp, err := c.do(ctx, http.MethodGet, c.repoURL("/commits/"+hash), nil, -1)
	if err != nil {
		return wire.Bundle{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return wire.Bundle{}, err
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return wire.Bundle{}, err
	}
	return wire.Decode(data)
}

// PutCommit uploads a bundle. The server verifies that it hashes to hash.
func (c *Client) PutCommit(ctx context.Context, hash string, bundle wire.Bundle) error {
	data, err := bundle.Encode()
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, http.MethodPut, c.repoURL("/commits/"+hash), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// StatObject returns the size of a stored object. A missing object yields
// ErrObjectNotFound.
func (c *Client) StatObject(ctx context.Context, hash string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, c.repoURL("/objects/"+hash), nil)
	if err != nil {
		return 0, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return 0, ErrObjectNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return 0, &Error{Status: resp.StatusCode, Message: statusMessage(resp)}
	}
	return resp.ContentLength, nil
}

// GetObject streams an object. The caller must close it.
func (c *Client) GetObject(ctx context.Context, hash string) (io.ReadCloser, error) {
	resp, err := c.do(ctx, http.MethodGet, c.repoURL("/objects/"+hash), nil, -1)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		drain(resp.Body)
		_ = resp.Body.Close()
		return nil, ErrObjectNotFound
	}
	if err := checkStatus(resp); err != nil {
		_ = resp.Body.Close()
		return nil, err
	}
	return resp.Body, nil
}

// PutObject uploads an object of exactly size bytes. The server verifies the
// content hash.
func (c *Client) PutObject(ctx context.Context, hash string, r io.Reader, size int64) error {
	resp, err := c.do(ctx, http.MethodPut, c.repoURL("/objects/"+hash), r, size)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

// GCResult is the summary of a server gc run.
type GCResult struct {
	DryRun      bool  `json:"dry_run"`
	Objects     int   `json:"objects"`
	ObjectBytes int64 `json:"object_bytes"`
	Commits     int   `json:"commits"`
	Manifests   int   `json:"manifests"`
	Files       int   `json:"files"`
	GraceNS     int64 `json:"grace_ns"`
}

// GCProgress is one progress line from a streaming gc request. Stage is
// "objects" after each deleted object or "metadata" after the prune.
type GCProgress struct {
	Stage     string `json:"stage"`
	Objects   int    `json:"objects"`
	Total     int    `json:"total"`
	Bytes     int64  `json:"bytes"`
	Commits   int    `json:"commits"`
	Manifests int    `json:"manifests"`
	Files     int    `json:"files"`
}

// GC asks the server to remove objects no commit references. GraceNS overrides
// the server's default grace period when non-nil. A non-nil progress function
// requests the server's streaming response and receives each progress line;
// servers that ignore the request still return a plain result.
func (c *Client) GC(ctx context.Context, dryRun bool, graceNS *int64, progress func(GCProgress)) (GCResult, error) {
	payload := map[string]any{"dry_run": dryRun}
	if graceNS != nil {
		payload["grace_ns"] = *graceNS
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return GCResult{}, err
	}
	target := c.repoURL("/gc")
	if progress != nil {
		target += "?progress=1"
	}
	resp, err := c.do(ctx, http.MethodPost, target, bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return GCResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return GCResult{}, err
	}

	decoder := json.NewDecoder(resp.Body)
	var result GCResult
	gotResult := false
	for {
		var doc struct {
			Stage       string `json:"stage"`
			Error       string `json:"error"`
			Objects     int    `json:"objects"`
			Total       int    `json:"total"`
			Bytes       int64  `json:"bytes"`
			Commits     int    `json:"commits"`
			Manifests   int    `json:"manifests"`
			Files       int    `json:"files"`
			DryRun      bool   `json:"dry_run"`
			ObjectBytes int64  `json:"object_bytes"`
			GraceNS     int64  `json:"grace_ns"`
		}
		if err := decoder.Decode(&doc); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return GCResult{}, err
		}
		if doc.Error != "" {
			return GCResult{}, errors.New(doc.Error)
		}
		if doc.Stage != "" {
			if progress != nil {
				progress(GCProgress{
					Stage:     doc.Stage,
					Objects:   doc.Objects,
					Total:     doc.Total,
					Bytes:     doc.Bytes,
					Commits:   doc.Commits,
					Manifests: doc.Manifests,
					Files:     doc.Files,
				})
			}
			continue
		}
		result = GCResult{
			DryRun:      doc.DryRun,
			Objects:     doc.Objects,
			ObjectBytes: doc.ObjectBytes,
			Commits:     doc.Commits,
			Manifests:   doc.Manifests,
			Files:       doc.Files,
			GraceNS:     doc.GraceNS,
		}
		gotResult = true
	}
	if !gotResult {
		return GCResult{}, errors.New("server returned no gc result")
	}
	return result, nil
}

// VerifyIssue is one integrity problem reported by the server.
type VerifyIssue struct {
	Object  string `json:"object,omitempty"`
	Path    string `json:"path,omitempty"`
	Problem string `json:"problem"`
}

// VerifyReport is the server's object integrity audit.
type VerifyReport struct {
	Files   int           `json:"files"`
	Chunks  int           `json:"chunks"`
	Objects int           `json:"objects"`
	Issues  []VerifyIssue `json:"issues"`
}

// VerifyRepo asks the server to rehash its stored objects and cross-check refs
// and metadata.
func (c *Client) VerifyRepo(ctx context.Context) (VerifyReport, error) {
	resp, err := c.do(ctx, http.MethodPost, c.repoURL("/verify"), nil, -1)
	if err != nil {
		return VerifyReport{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return VerifyReport{}, err
	}
	var report VerifyReport
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		return VerifyReport{}, err
	}
	return report, nil
}

// Health is the server's self-description.
type Health struct {
	Version string `json:"version"`
	Format  int    `json:"format"`
}

// Health asks the server for its version and storage format. Servers older
// than the format field report Format 0.
func (c *Client) Health(ctx context.Context) (Health, error) {
	resp, err := c.do(ctx, http.MethodGet, c.baseURL+"/v1/health", nil, -1)
	if err != nil {
		return Health{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return Health{}, err
	}
	var health Health
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return Health{}, err
	}
	return health, nil
}

// RepoInfo describes one repository and the objects it stores.
type RepoInfo struct {
	Name      string `json:"name"`
	Objects   int64  `json:"objects"`
	Bytes     int64  `json:"bytes"`
	MetaBytes int64  `json:"metadata_bytes"`
}

// RepoLimits is the server's per-repository quota. Zero means unlimited.
type RepoLimits struct {
	Objects int64 `json:"objects"`
	Bytes   int64 `json:"bytes"`
}

// RepoList is the repository inventory returned by ListRepos.
type RepoList struct {
	Repos  []RepoInfo `json:"repos"`
	Limits RepoLimits `json:"limits"`
}

// ListRepos returns every repository on the server with its object usage. It
// requires the server or administrative token.
func (c *Client) ListRepos(ctx context.Context) (RepoList, error) {
	resp, err := c.do(ctx, http.MethodGet, c.baseURL+"/v1/repos", nil, -1)
	if err != nil {
		return RepoList{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := checkStatus(resp); err != nil {
		return RepoList{}, err
	}
	var body RepoList
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return RepoList{}, err
	}
	return body, nil
}

// DeleteRepo removes a repository's objects and metadata from the server. It
// requires the server or administrative token.
func (c *Client) DeleteRepo(ctx context.Context, repo string) error {
	target := c.baseURL + "/v1/repos/" + url.PathEscape(repo)
	resp, err := c.do(ctx, http.MethodDelete, target, nil, -1)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return checkStatus(resp)
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return &Error{Status: resp.StatusCode, Message: statusMessage(resp)}
}

func statusMessage(resp *http.Response) string {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return resp.Status
	}
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &body) == nil && body.Error != "" {
		return body.Error
	}
	return strings.TrimSpace(string(data))
}

func drain(r io.Reader) {
	_, _ = io.Copy(io.Discard, r)
}

// StatusCode returns the HTTP status of a remote error, or 0.
func StatusCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}
