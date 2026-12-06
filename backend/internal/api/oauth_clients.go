package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/idna"
	"mystdio-deck/internal/db"
	"mystdio-deck/internal/targethttp"
)

var (
	oauthGrantTypes = []string{"authorization_code", "refresh_token"}
	errOAuthClient  = errors.New("invalid OAuth client")
)

type oauthClientMetadata struct {
	ID           string   `json:"client_id,omitempty"`
	Name         string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
	AuthMethod   string   `json:"token_endpoint_auth_method"`
	GrantTypes   []string `json:"grant_types"`
	Response     []string `json:"response_types"`
}

func oauthHTTPSURL(raw string) *url.URL {
	parsed := oauthURL(raw)
	if parsed == nil || parsed.Scheme != "https" {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if ip, err := netip.ParseAddr(host); err == nil {
		if targethttp.IsPublicIP(ip) {
			return parsed
		}
		return nil
	}
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") || strings.ContainsAny(host, ":[]%") {
		return nil
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return nil
	}
	tld := ascii[strings.LastIndex(ascii, ".")+1:]
	if tld == "" || !strings.ContainsAny(tld, "abcdefghijklmnopqrstuvwxyz") || strings.HasPrefix(tld, "0x") {
		return nil
	}
	return parsed
}

func oauthURL(raw string) *url.URL {
	decoded, err := url.PathUnescape(raw)
	if err != nil || raw != strings.TrimSpace(raw) || strings.ContainsAny(raw, "#") ||
		strings.ContainsAny(decoded, "\\*") || strings.IndexFunc(decoded, unicode.IsControl) >= 0 {
		return nil
	}
	u, err := targethttp.ParseURL(raw)
	if err != nil || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return nil
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return nil
	}
	return u
}

func oauthLoopbackURL(raw string) bool {
	u := oauthURL(raw)
	if u == nil || u.Scheme != "http" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1":
		return !strings.HasPrefix(u.Host, "[")
	case "::1":
		return strings.HasPrefix(u.Host, "[")
	default:
		return false
	}
}

func (metadata *oauthClientMetadata) validOptions() bool {
	if metadata.AuthMethod == "" {
		metadata.AuthMethod = "none"
	}
	if len(metadata.Name) > 256 || !slices.Contains([]string{"none", "client_secret_basic", "client_secret_post"}, metadata.AuthMethod) {
		return false
	}
	for _, grant := range metadata.GrantTypes {
		if !slices.Contains(oauthGrantTypes, grant) {
			return false
		}
	}
	for _, response := range metadata.Response {
		if response != "code" {
			return false
		}
	}
	return true
}

func validOAuthRedirects(redirects []string) bool {
	for _, redirect := range redirects {
		if oauthHTTPSURL(redirect) == nil && !oauthLoopbackURL(redirect) {
			return false
		}
	}
	return len(redirects) != 0
}

func (s *Server) oauthRegister(c *gin.Context) {
	var metadata oauthClientMetadata
	if err := decodeJSON(c, &metadata, oauthBodyLimit); err != nil {
		oauthError(c, http.StatusBadRequest, "invalid_client_metadata")
		return
	}
	if !validOAuthRedirects(metadata.RedirectURIs) {
		oauthError(c, http.StatusBadRequest, "invalid_redirect_uri")
		return
	}
	if !metadata.validOptions() {
		oauthError(c, http.StatusBadRequest, "invalid_client_metadata")
		return
	}
	id, err := randomKey(24)
	if err != nil || s.store == nil {
		oauthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	client := db.OAuthClient{
		ID: id, Name: metadata.Name, RedirectURIs: metadata.RedirectURIs, AuthMethod: metadata.AuthMethod,
		Source: "dcr", CreatedAt: time.Now().Unix(),
	}
	response := gin.H{
		"client_id": id, "client_id_issued_at": client.CreatedAt, "client_name": client.Name,
		"redirect_uris": client.RedirectURIs, "token_endpoint_auth_method": client.AuthMethod,
		"grant_types": oauthGrantTypes, "response_types": []string{"code"},
	}
	if client.AuthMethod != "none" {
		secret, err := randomKey(32)
		if err != nil {
			oauthError(c, http.StatusInternalServerError, "server_error")
			return
		}
		client.SecretHash = keyHash(secret)
		response["client_secret"], response["client_secret_expires_at"] = secret, 0
	}
	switch err := s.store.RegisterOAuthClient(c.Request.Context(), client); {
	case errors.Is(err, db.ErrOAuthClientLimit):
		oauthError(c, http.StatusTooManyRequests, "registration_limit_exceeded")
	case err != nil:
		oauthError(c, http.StatusInternalServerError, "server_error")
	default:
		c.JSON(http.StatusCreated, response)
	}
}

func newOAuthMetadataHTTP() *http.Client {
	client := targethttp.NewPublicClient(5 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func (s *Server) oauthClient(ctx context.Context, id string) (db.OAuthClient, error) {
	if s.store == nil {
		return db.OAuthClient{}, errors.New("OAuth store unavailable")
	}
	client, err := s.store.OAuthClientByID(ctx, id)
	if err == nil && client.RevokedAt != 0 {
		return db.OAuthClient{}, errOAuthClient
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return client, err
	}
	metadata, err := s.fetchOAuthMetadata(ctx, id)
	if err != nil {
		return db.OAuthClient{}, err
	}
	client = db.OAuthClient{
		ID: id, Name: metadata.Name, RedirectURIs: metadata.RedirectURIs,
		Source: "cimd", AuthMethod: "none", CreatedAt: time.Now().Unix(),
	}
	if err := s.store.RegisterOAuthClient(ctx, client); err != nil {
		if errors.Is(err, db.ErrOAuthClientLimit) {
			return db.OAuthClient{}, errOAuthClient
		}
		return db.OAuthClient{}, err
	}
	// A concurrent fetch may have registered this client first.
	client, err = s.store.OAuthClientByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && client.RevokedAt != 0) {
		return db.OAuthClient{}, errOAuthClient
	}
	return client, err
}

func (s *Server) fetchOAuthMetadata(ctx context.Context, id string) (oauthClientMetadata, error) {
	var metadata oauthClientMetadata
	u := oauthHTTPSURL(id)
	if u == nil || u.Path == "" || len(id) > maxURLBytes {
		return metadata, errOAuthClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, id, nil)
	if err != nil {
		return metadata, errOAuthClient
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.oauthMetadataHTTP.Do(req)
	if err != nil {
		return metadata, errOAuthClient
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return metadata, errOAuthClient
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, oauthBodyLimit+1))
	if err != nil || len(body) > oauthBodyLimit || json.Unmarshal(body, &metadata) != nil ||
		metadata.ID != id || strings.TrimSpace(metadata.Name) == "" || !validOAuthRedirects(metadata.RedirectURIs) ||
		!metadata.validOptions() || metadata.AuthMethod != "none" {
		return metadata, errOAuthClient
	}
	return metadata, nil
}
