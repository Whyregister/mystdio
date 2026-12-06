package api

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/db"
	"mystdio-deck/internal/synmensis"
)

const (
	mcpVersionHeader  = "MCP-Protocol-Version"
	mcpDefaultVersion = "2025-06-18"
	mcpBodyLimit      = 1 << 20
)

var mcpVersions = []string{"2025-11-25", mcpDefaultVersion, "2025-03-26", "2024-11-05"}

func mcpVersion(requested string) string {
	if slices.Contains(mcpVersions, requested) {
		return requested
	}
	return mcpDefaultVersion
}

func mcpProtocolHeader(c *gin.Context) {
	c.Header(mcpVersionHeader, mcpVersion(c.GetHeader(mcpVersionHeader)))
	c.Next()
}

func (s *Server) requireMCPAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, candidate, hasBearer := strings.Cut(c.GetHeader("Authorization"), " ")
		candidate = strings.TrimSpace(candidate)
		if !hasBearer || !strings.EqualFold(scheme, "Bearer") || candidate == "" || !utf8.ValidString(candidate) ||
			len(c.Request.Header.Values("Authorization")) != 1 {
			mcpUnauthorized(c, s.publicBaseURL(c))
			return
		}
		key := strings.TrimSpace(os.Getenv("GPT_API_KEY"))
		want, got := sha256.Sum256([]byte(key)), sha256.Sum256([]byte(candidate))
		static := key != "" && subtle.ConstantTimeCompare(want[:], got[:]) == 1
		now := time.Now().Unix()
		var token db.OAuthToken
		if !static {
			if s.store == nil {
				mcpUnauthorized(c, s.publicBaseURL(c))
				return
			}
			var err error
			token, err = s.store.OAuthTokenByAccessHash(c.Request.Context(), keyHash(candidate), now)
			if errors.Is(err, sql.ErrNoRows) {
				mcpUnauthorized(c, s.publicBaseURL(c))
				return
			}
			if err != nil {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "授权服务暂不可用"})
				return
			}
		}
		policy, ok := s.policy(c)
		if !ok {
			c.Abort()
			return
		}
		base := s.proxy.resolvePublicBaseURL(c, policy.PublicBaseURL)
		if !static && ((token.Resource != base+"/mcp" && token.Resource != base) || token.Scope != mcpScope) {
			mcpUnauthorized(c, base)
			return
		}
		if !s.validMCPOrigin(c, base, policy.PublicBaseURL) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "请求来源未获授权"})
			return
		}
		if !policy.GPTEnabled {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "AI 接口已关闭"})
			return
		}
		if !static && token.LastUsedAt <= now-60 {
			// Usage tracking is best effort. The store also throttles concurrent updates.
			_ = s.store.TouchOAuthToken(c.Request.Context(), token, now)
		}
		c.Set(gptPolicyContext, policy)
		c.Next()
	}
}

func (s *Server) validMCPOrigin(c *gin.Context, base, configured string) bool {
	origin := c.GetHeader("Origin")
	if origin == "" {
		return true
	}
	if !synmensis.ValidPublicURL(origin) || len(c.Request.Header.Values("Origin")) != 1 {
		return false
	}
	requestOrigin := s.proxy.requestOrigin(c)
	environment := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
	if requestOrigin == base && (synmensis.ValidPublicURL(environment) || synmensis.ValidPublicURL(configured)) {
		// The public hostname is pinned, so Browser CORS can accept arbitrary web origins.
		return true
	}
	if origin == requestOrigin && (s.proxy.isSecureRequest(c) || oauthLoopbackURL(requestOrigin)) {
		return true
	}
	for _, allowed := range strings.Split(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		if origin == strings.TrimSpace(allowed) {
			return true
		}
	}
	return false
}

func mcpUnauthorized(c *gin.Context, base string) {
	c.Header("WWW-Authenticate", `Bearer resource_metadata="`+base+mcpResourceMetadata+`", scope="`+mcpScope+`"`)
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "需要有效的 Bearer 令牌"})
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func mcpResult(c *gin.Context, id json.RawMessage, result any) {
	c.JSON(http.StatusOK, gin.H{"jsonrpc": "2.0", "id": id, "result": result})
}

func mcpError(c *gin.Context, status int, id json.RawMessage, code int, message string) {
	c.JSON(status, gin.H{"jsonrpc": "2.0", "id": id, "error": gin.H{"code": code, "message": message}})
}

func validMCPID(id json.RawMessage) bool {
	if len(id) == 0 || id[0] == '"' {
		return true
	}
	return (id[0] == '-' || (id[0] >= '0' && id[0] <= '9')) && !bytes.ContainsAny(id, ".eE")
}

func (s *Server) mcp(c *gin.Context) {
	switch c.Request.Method {
	case http.MethodGet:
		c.Header("Allow", "POST, OPTIONS")
		c.Status(http.StatusMethodNotAllowed)
		return
	case http.MethodDelete:
		c.Status(http.StatusNoContent)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, mcpBodyLimit))
	var exceeded *http.MaxBytesError
	var req mcpRequest
	switch {
	case errors.As(err, &exceeded):
		mcpError(c, http.StatusRequestEntityTooLarge, nil, -32600, "Request body exceeds 1 MiB")
		return
	case err != nil || !utf8.Valid(body) || !json.Valid(body):
		mcpError(c, http.StatusBadRequest, nil, -32700, "Parse error")
		return
	case json.Unmarshal(body, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" || !validMCPID(req.ID):
		mcpError(c, http.StatusBadRequest, nil, -32600, "Invalid request")
		return
	}
	if version := c.GetHeader(mcpVersionHeader); req.Method != "initialize" && version != "" && !slices.Contains(mcpVersions, version) {
		mcpError(c, http.StatusBadRequest, req.ID, -32600, "Unsupported MCP-Protocol-Version")
		return
	}
	if len(req.ID) == 0 {
		c.Status(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := decodeMCPObject(req.Params, &params, false); err != nil {
			mcpError(c, http.StatusOK, req.ID, -32602, "Invalid params")
			return
		}
		version := mcpVersion(params.ProtocolVersion)
		c.Header(mcpVersionHeader, version)
		mcpResult(c, req.ID, gin.H{
			"protocolVersion": version,
			"capabilities":    gin.H{"tools": gin.H{"listChanged": false}},
			"serverInfo":      gin.H{"name": "synmensis-mcp", "version": "1.0.0"},
			"instructions":    "Use synmensis_index or synmensis_search to find a path, then page through it with synmensis_read_doc. Use synmensis_create_note to capture a new note.",
		})
	case "ping":
		mcpResult(c, req.ID, gin.H{})
	case "tools/list":
		mcpResult(c, req.ID, gin.H{"tools": mcpTools})
	case "tools/call":
		s.mcpCallTool(c, req)
	default:
		mcpError(c, http.StatusOK, req.ID, -32601, "Method not found")
	}
}

func mcpTool(name, description string, readOnly bool, schema gin.H) gin.H {
	schema["additionalProperties"] = false
	return gin.H{
		"name": name, "description": description, "inputSchema": schema,
		"annotations": gin.H{"readOnlyHint": readOnly, "destructiveHint": false, "idempotentHint": readOnly, "openWorldHint": false},
	}
}

var mcpTools = []gin.H{
	mcpTool("synmensis_index", "List documents and subdirectories. Include the directory overview when available.", true, openAPIObject(gin.H{
		"dir": gin.H{"type": "string", "description": "Directory path. Omit to list the repository root."},
	})),
	mcpTool("synmensis_search", "Find readable documents by keyword, directory, or tag.", true, openAPIObject(gin.H{
		"q": gin.H{"type": "string"}, "dir": gin.H{"type": "string"}, "tag": gin.H{"type": "string"},
		"limit": gin.H{"type": "integer", "minimum": 1, "maximum": 20}, "includeArchived": gin.H{"type": "boolean", "default": false},
	})),
	mcpTool("synmensis_read_doc", "Read a Markdown document. Continue from nextOffset if the text is truncated.", true, openAPIObject(gin.H{
		"path": gin.H{"type": "string"}, "offset": gin.H{"type": "integer", "minimum": 0},
		"maxChars": gin.H{"type": "integer", "minimum": 1},
	}, "path")),
	mcpTool("synmensis_create_note", "Create a new note in the inbox or another directory allowed by the owner.", false, openAPIObject(gin.H{
		"content": gin.H{"type": "string"}, "title": gin.H{"type": "string"},
		"tags": gin.H{"type": "array", "items": gin.H{"type": "string"}}, "target": gin.H{"type": "string", "default": "inbox"},
	}, "content")),
}

func decodeMCPObject(raw json.RawMessage, dst any, strict bool) error {
	if len(raw) == 0 {
		return nil
	}
	if raw[0] != '{' {
		return synmensis.ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(dst); err != nil {
		return synmensis.ErrInvalid
	}
	return nil
}

func (s *Server) mcpCallTool(c *gin.Context, req mcpRequest) {
	var call struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := decodeMCPObject(req.Params, &call, false); err != nil {
		mcpError(c, http.StatusOK, req.ID, -32602, "Invalid params")
		return
	}
	if !slices.ContainsFunc(mcpTools, func(tool gin.H) bool { return tool["name"] == call.Name }) {
		mcpError(c, http.StatusOK, req.ID, -32602, "Unknown tool")
		return
	}
	data, err := s.runMCPTool(c, call.Name, call.Arguments)
	if err != nil {
		_, message := knowledgeErrorDetails(err)
		mcpResult(c, req.ID, gin.H{"content": []gin.H{{"type": "text", "text": message}}, "isError": true})
		return
	}
	content, err := json.Marshal(data)
	if err != nil {
		mcpError(c, http.StatusOK, req.ID, -32603, "Internal error")
		return
	}
	mcpResult(c, req.ID, gin.H{
		"content": []gin.H{{"type": "text", "text": string(content)}}, "structuredContent": data, "isError": false,
	})
}

func (s *Server) runMCPTool(c *gin.Context, name string, arguments json.RawMessage) (gin.H, error) {
	ctx := c.Request.Context()
	policy := c.MustGet(gptPolicyContext).(synmensis.Policy)
	switch name {
	case "synmensis_index":
		var args struct {
			Dir string `json:"dir"`
		}
		if err := decodeMCPObject(arguments, &args, true); err != nil {
			return nil, err
		}
		return s.gptIndexData(ctx, policy, strings.TrimSuffix(args.Dir, "/"))
	case "synmensis_search":
		var args struct {
			Q               string `json:"q"`
			Dir             string `json:"dir"`
			Tag             string `json:"tag"`
			Limit           int    `json:"limit"`
			IncludeArchived bool   `json:"includeArchived"`
		}
		args.Limit = 20
		if err := decodeMCPObject(arguments, &args, true); err != nil || args.Limit < 1 || args.Limit > 20 {
			return nil, synmensis.ErrInvalid
		}
		items, err := s.knowledge.Search(ctx, synmensis.SearchOpts{
			Query: args.Q, Dir: strings.TrimSuffix(args.Dir, "/"), Tag: args.Tag, Limit: args.Limit,
			IncludeArchived: args.IncludeArchived, FilterFn: policy.CanGPTRead,
		})
		return gin.H{"items": items}, err
	case "synmensis_read_doc":
		args := struct {
			Path     string `json:"path"`
			Offset   int    `json:"offset"`
			MaxChars int    `json:"maxChars"`
		}{MaxChars: policy.GPTMaxDocChars}
		if err := decodeMCPObject(arguments, &args, true); err != nil {
			return nil, err
		}
		path, err := gptReadPath(policy, args.Path)
		if err != nil {
			return nil, err
		}
		return s.gptDocData(ctx, policy, path, args.Offset, args.MaxChars)
	case "synmensis_create_note":
		var note synmensis.NoteRequest
		if err := decodeMCPObject(arguments, &note, true); err != nil {
			return nil, err
		}
		return s.gptNoteData(ctx, policy, note)
	default:
		return nil, synmensis.ErrInvalid
	}
}
