package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/synmensis"
)

const (
	gptPolicyContext = "gptPolicy"
	gptIndexMaxChars = 8000
)

func (s *Server) requireGPTAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := strings.TrimSpace(os.Getenv("GPT_API_KEY"))
		if key == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "GPT Actions 尚未配置"})
			return
		}
		scheme, candidate, ok := strings.Cut(c.GetHeader("Authorization"), " ")
		want, got := sha256.Sum256([]byte(key)), sha256.Sum256([]byte(candidate))
		if !ok || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "需要有效的 Bearer 密钥"})
			return
		}
		policy, ok := s.policy(c)
		if !ok {
			c.Abort()
			return
		}
		if !policy.GPTEnabled {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "GPT Actions 已关闭"})
			return
		}
		c.Set(gptPolicyContext, policy)
		c.Next()
	}
}

func (s *Server) gptIndex(c *gin.Context) {
	policy := c.MustGet(gptPolicyContext).(synmensis.Policy)
	result, err := s.gptIndexData(c.Request.Context(), policy, queryDir(c))
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) gptIndexData(ctx context.Context, policy synmensis.Policy, dir string) (gin.H, error) {
	if dir != "" && !policy.CanGPTRead(dir+"/note.md") {
		return nil, synmensis.ErrForbidden
	}
	items, err := s.knowledge.Tree(ctx, dir, policy.CanGPTRead)
	if err != nil {
		return nil, err
	}
	type entry struct {
		Path string `json:"path"`
		Type string `json:"type"`
		*synmensis.Metadata
	}
	results := []entry{}
	dirs := map[string]bool{}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	for _, item := range items {
		if !item.Regular() || !strings.EqualFold(path.Ext(item.Path), ".md") {
			continue
		}
		if head, _, nested := strings.Cut(strings.TrimPrefix(item.Path, prefix), "/"); nested {
			name := prefix + head
			if !dirs[name] {
				dirs[name] = true
				results = append(results, entry{Path: name, Type: "directory"})
			}
		} else {
			results = append(results, entry{Path: item.Path, Type: "document", Metadata: item.Metadata})
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Type != results[j].Type {
			return results[i].Type == "directory"
		}
		return results[i].Path < results[j].Path
	})
	response := gin.H{"dir": dir, "items": results}
	indexPath := "README.md"
	if dir != "" {
		indexPath = dir + "/_index.md"
	}
	if policy.CanGPTRead(indexPath) {
		doc, err := s.knowledge.RepoStore.ReadFile(ctx, indexPath, "")
		switch {
		case err == nil:
			content := []rune(doc.Content)
			end := min(len(content), policy.GPTMaxDocChars, gptIndexMaxChars)
			response["indexPath"] = indexPath
			response["indexContent"] = string(content[:end])
			response["indexTruncated"] = end < len(content)
		case !errors.Is(err, synmensis.ErrNotFound):
			return nil, err
		}
	}
	return response, nil
}

func (s *Server) gptDoc(c *gin.Context) {
	policy := c.MustGet(gptPolicyContext).(synmensis.Policy)
	name, err := gptReadPath(policy, c.Query("path"))
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	maxChars, sizeErr := strconv.Atoi(c.DefaultQuery("maxChars", strconv.Itoa(policy.GPTMaxDocChars)))
	if offsetErr != nil || sizeErr != nil || offset < 0 || maxChars <= 0 {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	result, err := s.gptDocData(c.Request.Context(), policy, name, offset, maxChars)
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, result)
}

func gptReadPath(policy synmensis.Policy, raw string) (string, error) {
	name, err := synmensis.NormalizePath(raw)
	if err != nil {
		return "", err
	}
	if !policy.CanGPTRead(name) {
		return "", synmensis.ErrForbidden
	}
	return name, nil
}

func (s *Server) gptDocData(ctx context.Context, policy synmensis.Policy, name string, offset, maxChars int) (gin.H, error) {
	if offset < 0 || maxChars <= 0 {
		return nil, synmensis.ErrInvalid
	}
	doc, err := s.knowledge.RepoStore.ReadFile(ctx, name, "")
	if err != nil {
		return nil, err
	}
	body := []rune(doc.Content)
	if offset > len(body) {
		return nil, synmensis.ErrInvalid
	}
	end := offset + min(len(body)-offset, maxChars, policy.GPTMaxDocChars)
	var next *int
	if end < len(body) {
		next = &end
	}
	return gin.H{
		"path": doc.Path, "content": string(body[offset:end]), "sha": doc.SHA, "meta": synmensis.ParseMetadata(doc.Path, doc.Content),
		"offset": offset, "nextOffset": next, "truncated": next != nil, "totalChars": len(body),
	}, nil
}

func (s *Server) gptInbox(c *gin.Context) {
	policy := c.MustGet(gptPolicyContext).(synmensis.Policy)
	var req synmensis.NoteRequest
	if err := decodeJSON(c, &req, 6*synmensis.MaxContentBytes+8192); err != nil {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	result, err := s.gptNoteData(c.Request.Context(), policy, req)
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) gptNoteData(ctx context.Context, policy synmensis.Policy, req synmensis.NoteRequest) (gin.H, error) {
	doc, err := s.knowledge.CreateGPTInboxNote(ctx, policy, req)
	if err != nil {
		return nil, err
	}
	return gin.H{"path": doc.Path, "sha": doc.SHA, "title": synmensis.ParseMetadata(doc.Path, doc.Content).Title}, nil
}

func openAPIResponse(description string, schema gin.H) gin.H {
	return gin.H{"description": description, "content": gin.H{"application/json": gin.H{"schema": schema}}}
}

func openAPIParam(name, typ, description string, required bool) gin.H {
	return gin.H{"name": name, "in": "query", "description": description, "required": required, "schema": gin.H{"type": typ}}
}

func openAPIObject(properties gin.H, required ...string) gin.H {
	schema := gin.H{"type": "object", "properties": properties}
	if len(required) != 0 {
		schema["required"] = required
	}
	return schema
}

func (s *Server) gptOpenAPI(c *gin.Context) {
	schemaType := func(typ string) gin.H { return gin.H{"type": typ} }
	str, integer := schemaType("string"), schemaType("integer")
	array := func(items gin.H) gin.H { return gin.H{"type": "array", "items": items} }
	meta := openAPIObject(gin.H{"title": str, "tags": array(str), "status": str, "updatedAt": str})
	item := openAPIObject(gin.H{"path": str, "type": str, "title": str, "tags": array(str), "status": str, "updatedAt": str}, "path", "type")
	index := openAPIObject(gin.H{
		"dir": str, "items": array(item),
		"indexPath":      gin.H{"type": "string", "description": "Readable README.md at the root or _index.md in the requested directory. Omitted when unavailable."},
		"indexContent":   gin.H{"type": "string", "maxLength": gptIndexMaxChars, "description": "Overview text, capped by the site policy and 8000 Unicode characters."},
		"indexTruncated": schemaType("boolean"),
	}, "dir", "items")
	searchItem := openAPIObject(gin.H{"path": str, "sha": str, "title": str, "tags": array(str), "status": str, "updatedAt": str, "snippet": str}, "path", "snippet")
	errBody := openAPIObject(gin.H{"error": str}, "error")
	operation := func(id, description string, response gin.H, params ...gin.H) gin.H {
		op := gin.H{"operationId": id, "description": description, "responses": gin.H{
			"200": openAPIResponse("Success", response),
			"400": openAPIResponse("Invalid input", errBody),
			"401": openAPIResponse("Missing or invalid Bearer credential", errBody),
			"403": openAPIResponse("Disabled or forbidden by policy", errBody),
			"404": openAPIResponse("Document does not exist", errBody),
			"409": openAPIResponse("Write conflict", errBody),
			"429": openAPIResponse("Rate limit exceeded", errBody),
			"502": openAPIResponse("Repository or index unavailable", errBody),
			"503": openAPIResponse("Integration unavailable", errBody),
		}}
		if len(params) != 0 {
			op["parameters"] = params
		}
		return op
	}
	dir := openAPIParam("dir", "string", "Repository directory. Omit to start at the root.", false)
	inbox := operation("createSynmensisNote", "Create a new note in the inbox unless an explicitly allowed target is requested. Confirm consequential writes with the user.", openAPIObject(gin.H{"path": str, "sha": str, "title": str}, "path"))
	inbox["x-openai-isConsequential"] = true
	inbox["requestBody"] = gin.H{"required": true, "content": gin.H{"application/json": gin.H{"schema": openAPIObject(gin.H{"target": gin.H{"type": "string", "default": "inbox"}, "title": str, "tags": array(str), "content": str}, "content")}}}
	c.JSON(http.StatusOK, gin.H{
		"openapi":    "3.1.0",
		"info":       gin.H{"title": "Synmensis Knowledge Base", "version": "1.0.0", "description": "Browse one directory at a time or search for relevant documents. Open only the matching paths; when a document is truncated, continue from nextOffset. Use the inbox action for new notes."},
		"servers":    []gin.H{{"url": s.publicBaseURL(c)}},
		"components": gin.H{"schemas": gin.H{"DocumentMetadata": meta}, "securitySchemes": gin.H{"bearerAuth": gin.H{"type": "http", "scheme": "bearer"}}},
		"security":   []gin.H{{"bearerAuth": []string{}}},
		"paths": gin.H{
			"/api/gpt/index": gin.H{"get": operation("listSynmensisDirectory", "List readable documents and child directories with an overview when available. Start at the root and drill down as needed. If the overview is truncated, read indexPath with readSynmensisDocument.", index, dir)},
			"/api/gpt/search": gin.H{"get": operation("searchSynmensis", "Find relevant documents by keyword, directory or tag. Archived results are excluded by default.",
				openAPIObject(gin.H{"items": array(searchItem)}, "items"), openAPIParam("q", "string", "Keywords, including short Chinese or English terms.", false), dir,
				openAPIParam("tag", "string", "Exact frontmatter tag.", false), openAPIParam("limit", "integer", "Result count, maximum 20.", false), openAPIParam("includeArchived", "boolean", "Include archived or outdated results.", false))},
			"/api/gpt/doc": gin.H{"get": operation("readSynmensisDocument", "Read a document returned by index or search. Use nextOffset for the next chunk if truncated.",
				openAPIObject(gin.H{"path": str, "sha": str, "content": str, "meta": gin.H{"$ref": "#/components/schemas/DocumentMetadata"}, "offset": integer, "nextOffset": gin.H{"type": []string{"integer", "null"}}, "totalChars": integer, "truncated": schemaType("boolean")}, "path", "content", "nextOffset"),
				openAPIParam("path", "string", "Exact repository path.", true), openAPIParam("offset", "integer", "Zero-based Unicode character offset.", false), openAPIParam("maxChars", "integer", "Requested character count, subject to site policy.", false))},
			"/api/gpt/inbox": gin.H{"post": inbox},
		},
	})
}
