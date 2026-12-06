package api

import (
	"errors"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/synmensis"
)

func (s *Server) policy(c *gin.Context) (synmensis.Policy, bool) {
	if p, exists := c.Get(gptPolicyContext); exists {
		return p.(synmensis.Policy), true
	}
	if s.knowledge == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "知识库服务暂不可用"})
		return synmensis.Policy{}, false
	}
	policy, err := s.knowledge.Policy(c.Request.Context())
	if err != nil {
		knowledgeError(c, err, nil)
		return synmensis.Policy{}, false
	}
	return policy, true
}

func knowledgeError(c *gin.Context, err error, latest any) {
	status, message := knowledgeErrorDetails(err)
	payload := gin.H{"error": message}
	if status == http.StatusConflict {
		payload["latest"] = latest
	}
	c.JSON(status, payload)
}

func knowledgeErrorDetails(err error) (int, string) {
	switch {
	case errors.Is(err, synmensis.ErrConflict):
		return http.StatusConflict, "文件已被其他端更新，请核对最新版本"
	case errors.Is(err, synmensis.ErrForbidden):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, synmensis.ErrNotFound):
		return http.StatusNotFound, err.Error()
	case errors.Is(err, synmensis.ErrPath), errors.Is(err, synmensis.ErrInvalid), errors.Is(err, synmensis.ErrContent):
		return http.StatusBadRequest, err.Error()
	default:
		return http.StatusBadGateway, "知识库操作失败，请检查仓库连接或索引状态"
	}
}

func queryDir(c *gin.Context) string { return strings.TrimSuffix(c.Query("dir"), "/") }

func (s *Server) webTree(c *gin.Context) {
	policy, ok := s.policy(c)
	if !ok {
		return
	}
	items, err := s.knowledge.Tree(c.Request.Context(), queryDir(c), policy.CanWebRead)
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	store := s.knowledge.RepoStore
	repo, branch := store.RepoInfo()
	c.JSON(http.StatusOK, gin.H{"items": items, "mode": store.Mode(), "repo": repo, "branch": branch})
}

func (s *Server) search(c *gin.Context, gpt bool) {
	policy, ok := s.policy(c)
	if !ok {
		return
	}
	filter, maxLimit, archivedDefault := policy.CanWebRead, 100, "true"
	if gpt {
		filter, maxLimit, archivedDefault = policy.CanGPTRead, 20, "false"
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit <= 0 {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	include, err := strconv.ParseBool(c.DefaultQuery("includeArchived", archivedDefault))
	if err != nil {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	result, err := s.knowledge.Search(c.Request.Context(), synmensis.SearchOpts{
		Query: c.Query("q"), Dir: queryDir(c), Tag: c.Query("tag"), Limit: min(maxLimit, limit), IncludeArchived: include, FilterFn: filter,
	})
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": result})
}

func (s *Server) syncIndex(c *gin.Context, force bool) {
	if _, ok := s.policy(c); !ok {
		return
	}
	result, err := s.knowledge.Sync(c.Request.Context(), force)
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) webDoc(c *gin.Context) {
	policy, ok := s.policy(c)
	if !ok {
		return
	}
	name, err := synmensis.NormalizePath(c.Query("path"))
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	if c.Request.Method == http.MethodGet {
		doc, err := s.knowledge.RepoStore.ReadFile(c.Request.Context(), name, "")
		if err != nil {
			knowledgeError(c, err, nil)
			return
		}
		c.JSON(http.StatusOK, synmensis.WebDocument(doc, policy))
		return
	}
	if !policy.CanWebWrite(name) {
		knowledgeError(c, synmensis.ErrForbidden, nil)
		return
	}
	var body struct {
		Content     *string `json:"content"`
		ExpectedSHA string  `json:"expectedSha"`
		Message     string  `json:"message"`
	}
	method := c.Request.Method
	if err := decodeJSON(c, &body, 6*synmensis.MaxContentBytes+8192); err != nil ||
		method != http.MethodDelete && body.Content == nil ||
		(method == http.MethodPost) != (body.ExpectedSHA == "") || len(body.Message) > 1000 {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	ctx := c.Request.Context()
	message := strings.TrimSpace(body.Message)
	if message == "" {
		message = path.Base(name)
	}
	switch method {
	case http.MethodDelete:
		if err := s.knowledge.DeleteFile(ctx, name, body.ExpectedSHA, "edit(deck): delete "+message); err != nil {
			var latest *synmensis.FileDocument
			if errors.Is(err, synmensis.ErrConflict) {
				latest, _ = s.knowledge.RepoStore.ReadFile(ctx, name, "")
			}
			knowledgeError(c, err, synmensis.WebDocument(latest, policy))
			return
		}
		c.JSON(http.StatusOK, gin.H{"deleted": name})
	default:
		status, prefix := http.StatusOK, "edit(deck): "
		if method == http.MethodPost {
			status, prefix = http.StatusCreated, "note(deck): "
		}
		doc, err := s.knowledge.WriteFile(ctx, name, *body.Content, body.ExpectedSHA, prefix+message)
		result := synmensis.WebDocument(doc, policy)
		if err != nil {
			knowledgeError(c, err, result)
			return
		}
		c.JSON(status, result)
	}
}

func (s *Server) listReviews(c *gin.Context) {
	if _, ok := s.policy(c); !ok {
		return
	}
	items, err := s.knowledge.ListReviews(c.Request.Context())
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) reviewDetail(c *gin.Context) {
	if _, ok := s.policy(c); !ok {
		return
	}
	review, err := s.knowledge.Review(c.Request.Context(), c.Query("path"))
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, review)
}

func (s *Server) decideReview(c *gin.Context) {
	if _, ok := s.policy(c); !ok {
		return
	}
	var body struct {
		Path        string               `json:"path"`
		ExpectedSHA string               `json:"expectedSha"`
		Decisions   []synmensis.Decision `json:"decisions"`
	}
	if err := decodeJSON(c, &body, 64<<10); err != nil {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	doc, err := s.knowledge.DecideReview(c.Request.Context(), body.Path, body.ExpectedSHA, body.Decisions)
	var result *synmensis.Review
	if doc != nil {
		review := synmensis.ParseReview(doc.Path, doc.SHA, doc.Content)
		result = &review
	}
	if err != nil {
		knowledgeError(c, err, result)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (s *Server) quickNote(c *gin.Context) {
	policy, ok := s.policy(c)
	if !ok {
		return
	}
	var body synmensis.NoteRequest
	if err := decodeJSON(c, &body, 6*synmensis.MaxContentBytes+8192); err != nil {
		knowledgeError(c, synmensis.ErrInvalid, nil)
		return
	}
	doc, err := s.knowledge.CreateQuickNote(c.Request.Context(), policy, body)
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusCreated, synmensis.WebDocument(doc, policy))
}
