package synmensis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mystdio-deck/internal/targethttp"
)

type ForgejoStore struct {
	client   *http.Client
	endpoint url.URL
	token    string
	repo     string
	branch   string

	identity forgejoIdentity
}

type forgejoIdentity struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func ConfiguredForgejo() (*ForgejoStore, error) {
	base := strings.TrimSpace(os.Getenv("FORGEJO_BASE_URL"))
	token := env("FORGEJO_DECK_TOKEN", strings.TrimSpace(os.Getenv("FORGEJO_TOKEN")))
	repo := strings.TrimSpace(os.Getenv("FORGEJO_REPO"))
	if base == "" {
		return nil, nil
	}
	_, pathErr := NormalizePath(repo)
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || pathErr != nil || strings.IndexFunc(repo, unicode.IsSpace) >= 0 {
		return nil, errors.New("FORGEJO_REPO must be owner/repo")
	}
	endpoint, err := targethttp.ParseURL(base)
	if err != nil || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || endpoint.Fragment != "" {
		return nil, errors.New("FORGEJO_BASE_URL must be an HTTP(S) base URL")
	}

	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/api/v1/repos/" + repo
	endpoint.RawPath = ""
	client := targethttp.NewPrivateClient(8 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &ForgejoStore{
		client: client, endpoint: *endpoint, token: token, repo: repo,
		branch: env("FORGEJO_BRANCH", "main"),
		identity: forgejoIdentity{
			Name:  env("FORGEJO_AUTHOR_NAME", "MyStdio Deck"),
			Email: env("FORGEJO_AUTHOR_EMAIL", "deck@mystdio.local"),
		},
	}, nil
}

type forgejoContent struct {
	SHA       string    `json:"sha"`
	Content   *string   `json:"content"`
	UpdatedAt time.Time `json:"last_committer_date"`
	Type      string    `json:"type"`
}

func (s *ForgejoStore) Mode() string               { return "forgejo" }
func (s *ForgejoStore) RepoInfo() (string, string) { return s.repo, s.branch }

func (s *ForgejoStore) ReadFile(ctx context.Context, name, ifNoneMatch string) (*FileDocument, error) {
	if _, err := NormalizePath(name); err != nil {
		return nil, err
	}
	var result forgejoContent
	if err := s.request(ctx, http.MethodGet, "/contents/"+name, url.Values{"ref": {s.branch}}, ifNoneMatch, nil, &result); err != nil {
		return nil, err
	}
	if result.Type != "" && result.Type != "file" {
		return nil, ErrNotFound
	}
	if result.SHA != "" && matchesETag(ifNoneMatch, result.SHA) {
		return s.document(name, "", result.SHA, result.UpdatedAt), ErrNotModified
	}
	if result.SHA == "" || result.Content == nil {
		return nil, errors.New("Forgejo did not return file contents and blob SHA")
	}
	data, err := decodeForgejoBase64(*result.Content)
	if err != nil || !utf8.Valid(data) || len(data) > MaxContentBytes || bytes.ContainsRune(data, 0) {
		return nil, ErrContent
	}
	return s.document(name, string(data), result.SHA, result.UpdatedAt), nil
}

func (s *ForgejoStore) WriteFile(ctx context.Context, name, content, expectedSHA, message string) (*FileDocument, error) {
	if err := validateWrite(name, content); err != nil {
		return nil, err
	}
	payload := struct {
		Content   string          `json:"content"`
		SHA       string          `json:"sha,omitempty"`
		Branch    string          `json:"branch"`
		Message   string          `json:"message"`
		Author    forgejoIdentity `json:"author"`
		Committer forgejoIdentity `json:"committer"`
	}{
		Content: base64.StdEncoding.EncodeToString([]byte(content)), SHA: expectedSHA,
		Branch: s.branch, Message: message, Author: s.identity, Committer: s.identity,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var result struct {
		Content forgejoContent `json:"content"`
		Commit  struct {
			Created   time.Time `json:"created"`
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	method := http.MethodPut
	if expectedSHA == "" {
		// The create endpoint cannot overwrite an existing file.
		method = http.MethodPost
	}
	if err := s.request(ctx, method, "/contents/"+name, nil, "", body, &result); err != nil {
		return nil, err
	}
	if result.Content.SHA == "" {
		return nil, errors.New("Forgejo did not return the written file's blob SHA")
	}
	updated := result.Content.UpdatedAt
	if updated.IsZero() {
		updated = result.Commit.Committer.Date
	}
	if updated.IsZero() {
		updated = result.Commit.Created
	}
	return s.document(name, content, result.Content.SHA, updated), nil
}

func (s *ForgejoStore) request(ctx context.Context, method, suffix string, query url.Values, ifNoneMatch string, body []byte, result any) error {
	endpoint := s.endpoint
	endpoint.Path += suffix
	const treePrefix = "/git/trees/"
	if ref, ok := strings.CutPrefix(suffix, treePrefix); ok {
		endpoint.RawPath = s.endpoint.EscapedPath() + treePrefix + url.PathEscape(ref)
	}
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if s.token != "" {
		req.Header.Set("Authorization", "token "+s.token)
	}
	req.Header.Set("Accept", "application/json")
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("Forgejo %s request: %w", method, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
		if result == nil {
			return nil
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(result); err != nil {
			return fmt.Errorf("decode Forgejo %s response: %w", method, err)
		}
		return nil
	case http.StatusNoContent:
		if method == http.MethodDelete {
			return nil
		}
	case http.StatusNotModified:
		return ErrNotModified
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusConflict, http.StatusUnprocessableEntity:
		if method != http.MethodGet {
			return ErrConflict
		}
	}
	return fmt.Errorf("Forgejo %s returned HTTP %d", method, res.StatusCode)
}

func (s *ForgejoStore) document(name, content, sha string, updated time.Time) *FileDocument {
	doc := &FileDocument{Content: content, SHA: sha, Mode: "forgejo", Repo: s.repo, Branch: s.branch, Path: name}
	if !updated.IsZero() {
		doc.UpdatedAt = updated.UnixMilli()
	}
	return doc
}

func (s *ForgejoStore) DeleteFile(ctx context.Context, name, expectedSHA, message string) error {
	if err := validateWrite(name, ""); err != nil {
		return err
	}
	if expectedSHA == "" {
		return ErrInvalid
	}
	body, err := json.Marshal(struct {
		SHA       string          `json:"sha"`
		Branch    string          `json:"branch"`
		Message   string          `json:"message"`
		Author    forgejoIdentity `json:"author"`
		Committer forgejoIdentity `json:"committer"`
	}{expectedSHA, s.branch, message, s.identity, s.identity})
	if err != nil {
		return err
	}
	return s.request(ctx, http.MethodDelete, "/contents/"+name, nil, "", body, nil)
}

func (s *ForgejoStore) ListTree(ctx context.Context) (string, []TreeEntry, error) {
	entries := []TreeEntry{}
	ref, treeSHA := s.branch, ""
	seen := map[string]bool{}
	query := url.Values{"recursive": {"1"}}
	for page := 1; ; page++ {
		var result struct {
			SHA       string      `json:"sha"`
			Entries   []TreeEntry `json:"tree"`
			Truncated bool        `json:"truncated"`
			Total     int         `json:"total_count"`
		}
		if page > 1 {
			query.Set("page", strconv.Itoa(page))
		}
		if err := s.request(ctx, http.MethodGet, "/git/trees/"+ref, query, "", nil, &result); err != nil {
			return "", nil, err
		}
		if page == 1 {
			treeSHA = result.SHA
			if result.Truncated {
				log.Print("Forgejo Git tree is paginated")
			}
			if treeSHA != "" {
				ref = treeSHA
			}
		} else if result.SHA != treeSHA || len(result.Entries) == 0 {
			return "", nil, errors.New("Forgejo returned an incomplete Git tree")
		}
		for _, item := range result.Entries {
			if seen[item.Path] {
				return "", nil, errors.New("Forgejo returned a repeated Git tree path")
			}
			seen[item.Path] = true
			entries = append(entries, item)
		}
		if result.Total > 0 && len(entries) >= result.Total || !result.Truncated && len(entries) >= result.Total {
			return treeSHA, entries, nil
		}
	}
}

func (s *ForgejoStore) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	if _, err := NormalizePath(sha); err != nil || strings.Contains(sha, "/") {
		return nil, ErrInvalid
	}
	var result struct {
		Content *string `json:"content"`
	}
	if err := s.request(ctx, http.MethodGet, "/git/blobs/"+sha, nil, "", nil, &result); err != nil {
		return nil, err
	}
	if result.Content == nil {
		return nil, ErrContent
	}
	data, err := decodeForgejoBase64(*result.Content)
	if err != nil || len(data) > MaxContentBytes {
		return nil, ErrContent
	}
	return data, nil
}

func decodeForgejoBase64(content string) ([]byte, error) {
	encoded := strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return -1
		}
		return char
	}, content)
	return base64.StdEncoding.DecodeString(encoded)
}
