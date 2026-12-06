package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/db"
)

const (
	mcpScope            = "mcp:tools"
	mcpResourceMetadata = "/.well-known/oauth-protected-resource/mcp"
	oauthBodyLimit      = 32 << 10
	accessLifetime      = time.Hour
	refreshLifetime     = 30 * 24 * time.Hour
)

func (s *Server) mountRemoteMCP(r *gin.Engine) {
	for _, route := range []string{"/.well-known/oauth-protected-resource", mcpResourceMetadata} {
		r.GET(route, remoteCORS, s.oauthResourceMetadata)
		r.OPTIONS(route, remoteCORS)
	}
	for _, route := range []string{"/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"} {
		r.GET(route, remoteCORS, s.oauthServerMetadata)
		r.OPTIONS(route, remoteCORS)
	}
	for _, route := range []string{"/oauth/register", "/oauth/token", "/oauth/revoke"} {
		r.OPTIONS(route, remoteCORS)
	}
	r.POST("/oauth/register", remoteCORS, oauthNoStore, rateLimit(10), s.oauthRegister)
	r.GET("/oauth/authorize", oauthPageHeaders, rateLimit(20), s.oauthAuthorize)
	r.POST("/oauth/authorize", oauthPageHeaders, rateLimit(5), s.oauthAuthorize)
	r.POST("/oauth/token", remoteCORS, oauthNoStore, rateLimit(20), s.oauthToken)
	r.POST("/oauth/revoke", remoteCORS, oauthNoStore, rateLimit(20), s.oauthRevoke)

	r.Match([]string{http.MethodGet, http.MethodPost, http.MethodDelete}, "/mcp",
		remoteCORS, oauthNoStore, mcpProtocolHeader, rateLimit(60), s.requireMCPAuth(), s.mcp)
	r.OPTIONS("/mcp", mcpProtocolHeader, remoteCORS)
}

func remoteCORS(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version, Mcp-Session-Id")
	c.Header("Access-Control-Expose-Headers", "MCP-Protocol-Version, WWW-Authenticate")
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

func oauthNoStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Next()
}

func (s *Server) publicBaseURL(c *gin.Context) string {
	var publicBase string
	if s.knowledge != nil {
		if policy, err := s.knowledge.Policy(c.Request.Context()); err == nil {
			publicBase = policy.PublicBaseURL
		}
	}
	return s.proxy.resolvePublicBaseURL(c, publicBase)
}

func (s *Server) oauthResourceMetadata(c *gin.Context) {
	base := s.publicBaseURL(c)
	c.JSON(http.StatusOK, gin.H{
		"resource": base + "/mcp", "authorization_servers": []string{base},
		"bearer_methods_supported": []string{"header"}, "scopes_supported": []string{mcpScope},
	})
}

func (s *Server) oauthServerMetadata(c *gin.Context) {
	base := s.publicBaseURL(c)
	c.JSON(http.StatusOK, gin.H{
		"issuer":                                         base,
		"authorization_endpoint":                         base + "/oauth/authorize",
		"token_endpoint":                                 base + "/oauth/token",
		"registration_endpoint":                          base + "/oauth/register",
		"revocation_endpoint":                            base + "/oauth/revoke",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          oauthGrantTypes,
		"token_endpoint_auth_methods_supported":          []string{"none", "client_secret_post", "client_secret_basic"},
		"code_challenge_methods_supported":               []string{"S256"},
		"scopes_supported":                               []string{mcpScope},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

func oauthResource(base, requested string) (string, bool) {
	switch strings.TrimRight(requested, "/") {
	case base, base + "/mcp":
		return base + "/mcp", true
	}
	return base + "/mcp", requested == ""
}

func oauthError(c *gin.Context, status int, code string) {
	c.JSON(status, gin.H{"error": code})
}

var errOAuthParams = errors.New("invalid OAuth parameters")

func oauthForm(c *gin.Context, readJSON bool) (url.Values, error) {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil {
		return nil, errOAuthParams
	}
	if readJSON && mediaType == "application/json" {
		var params map[string]string
		if err := decodeJSON(c, &params, oauthBodyLimit); err != nil || params == nil {
			return nil, errOAuthParams
		}
		values := make(url.Values, len(params))
		for name, value := range params {
			values.Set(name, value)
		}
		return values, nil
	}
	if mediaType != "application/x-www-form-urlencoded" {
		return nil, errOAuthParams
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, oauthBodyLimit)
	if err := c.Request.ParseForm(); err != nil {
		return nil, errOAuthParams
	}
	return c.Request.PostForm, nil
}

func uniqueOAuthParams(values url.Values) bool {
	for _, entries := range values {
		if len(entries) != 1 {
			return false
		}
	}
	return true
}

func (s *Server) oauthAuthenticateClient(c *gin.Context, params url.Values) (db.OAuthClient, bool) {
	id, secret, method := params.Get("client_id"), params.Get("client_secret"), "none"
	if c.GetHeader("Authorization") != "" {
		rawID, rawSecret, ok := c.Request.BasicAuth()
		idDecoded, idErr := url.QueryUnescape(rawID)
		secretDecoded, secretErr := url.QueryUnescape(rawSecret)
		if !ok || idErr != nil || secretErr != nil || params.Has("client_id") || params.Has("client_secret") {
			oauthError(c, http.StatusBadRequest, "invalid_request")
			return db.OAuthClient{}, false
		}
		id, secret, method = idDecoded, secretDecoded, "client_secret_basic"
	} else if params.Has("client_secret") {
		method = "client_secret_post"
	}
	client, err := s.oauthClient(c.Request.Context(), id)
	if err == nil && client.AuthMethod == method && (method == "none" ||
		subtle.ConstantTimeCompare([]byte(client.SecretHash), []byte(keyHash(secret))) == 1) {
		return client, true
	}
	if err != nil && !errors.Is(err, errOAuthClient) {
		oauthError(c, http.StatusInternalServerError, "server_error")
	} else if method == "client_secret_basic" && (err == nil || !strings.HasPrefix(id, "https://")) {
		c.Header("WWW-Authenticate", `Basic realm="oauth"`)
		oauthError(c, http.StatusUnauthorized, "invalid_client")
	} else {
		oauthError(c, http.StatusBadRequest, "invalid_client")
	}
	return db.OAuthClient{}, false
}

func (s *Server) oauthToken(c *gin.Context) {
	params, err := oauthForm(c, true)
	if err != nil || !uniqueOAuthParams(params) {
		oauthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	grant := params.Get("grant_type")
	if grant == "" {
		oauthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	if !slices.Contains(oauthGrantTypes, grant) {
		oauthError(c, http.StatusBadRequest, "unsupported_grant_type")
		return
	}
	client, ok := s.oauthAuthenticateClient(c, params)
	if !ok {
		return
	}
	resource, ok := oauthResource(s.publicBaseURL(c), params.Get("resource"))
	if !ok {
		oauthError(c, http.StatusBadRequest, "invalid_target")
		return
	}
	ctx := c.Request.Context()
	switch grant {
	case "authorization_code":
		code, redirect, verifier := params.Get("code"), params.Get("redirect_uri"), params.Get("code_verifier")
		if code == "" || redirect == "" || !validPKCEVerifier(verifier) {
			oauthError(c, http.StatusBadRequest, "invalid_grant")
			return
		}
		s.issueOAuthToken(c, client.ID, func(token *db.OAuthToken) error {
			proof := db.OAuthCode{
				Hash: keyHash(code), ClientID: client.ID, RedirectURI: redirect,
				Challenge: pkceChallenge(verifier), Resource: resource,
			}
			return s.store.ConsumeOAuthCode(ctx, proof, token)
		})
	case "refresh_token":
		refresh := params.Get("refresh_token")
		if refresh == "" {
			oauthError(c, http.StatusBadRequest, "invalid_grant")
			return
		}
		if scope := params.Get("scope"); scope != "" && scope != mcpScope {
			oauthError(c, http.StatusBadRequest, "invalid_scope")
			return
		}
		s.issueOAuthToken(c, client.ID, func(token *db.OAuthToken) error {
			return s.store.RotateOAuthRefreshToken(ctx, keyHash(refresh), resource, token)
		})
	}
}

func validPKCEVerifier(verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, r := range verifier {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~", r) {
			return false
		}
	}
	return true
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Server) issueOAuthToken(c *gin.Context, clientID string, save func(*db.OAuthToken) error) {
	id, idErr := randomKey(18)
	access, accessErr := randomKey(32)
	refresh, refreshErr := randomKey(32)
	if idErr != nil || accessErr != nil || refreshErr != nil {
		oauthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	now := time.Now()
	token := db.OAuthToken{
		ID: id, ClientID: clientID, AccessHash: keyHash(access), RefreshHash: keyHash(refresh),
		CreatedAt: now.Unix(), AccessExpiresAt: now.Add(accessLifetime).Unix(), RefreshExpiresAt: now.Add(refreshLifetime).Unix(),
	}
	switch err := save(&token); {
	case errors.Is(err, sql.ErrNoRows):
		oauthError(c, http.StatusBadRequest, "invalid_grant")
	case errors.Is(err, db.ErrOAuthResource):
		oauthError(c, http.StatusBadRequest, "invalid_target")
	case err != nil:
		oauthError(c, http.StatusInternalServerError, "server_error")
	default:
		c.JSON(http.StatusOK, gin.H{
			"access_token": access, "refresh_token": refresh, "token_type": "Bearer",
			"expires_in": int(accessLifetime / time.Second), "scope": token.Scope,
		})
	}
}

func (s *Server) oauthRevoke(c *gin.Context) {
	params, err := oauthForm(c, true)
	token := params.Get("token")
	if err != nil || !uniqueOAuthParams(params) || token == "" {
		oauthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	var clientID string
	if params.Has("client_id") || params.Has("client_secret") || c.GetHeader("Authorization") != "" {
		client, ok := s.oauthAuthenticateClient(c, params)
		if !ok {
			return
		}
		clientID = client.ID
	}
	if s.store == nil || s.store.RevokeOAuthTokenByHash(c.Request.Context(), keyHash(token), clientID, time.Now().Unix()) != nil {
		oauthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	c.Status(http.StatusOK)
}
