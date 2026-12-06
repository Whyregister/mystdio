package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"mystdio-deck/internal/todo"
)

func (s *Server) getTodo(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	validator := strings.Join(c.Request.Header.Values("If-None-Match"), ",")
	doc, err := s.todo.Get(c.Request.Context(), validator)
	if errors.Is(err, todo.ErrNotModified) {
		if doc != nil {
			c.Header("ETag", strconv.Quote(doc.SHA))
		} else if tag := strings.TrimPrefix(strings.TrimSpace(validator), "W/"); tag != "" && tag != "*" && !strings.Contains(tag, ",") {
			// Forgejo can return 304 without the blob SHA in a response body.
			c.Header("ETag", strconv.Quote(strings.Trim(tag, `"`)))
		}
		c.Status(http.StatusNotModified)
		return
	}
	writeTodoResult(c, doc, err, "")
}

func (s *Server) applyTodoOps(c *gin.Context) {
	var request struct {
		ExpectedSHA string           `json:"expectedSha"`
		Ops         []todo.Operation `json:"ops"`
	}
	if err := decodeTodoJSON(c, &request, 128<<10); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "TODO.md 操作请求无效"})
		return
	}
	doc, err := s.todo.ApplyOps(c.Request.Context(), request.ExpectedSHA, request.Ops)
	writeTodoResult(c, doc, err, "TODO.md 已被其他端更新，请刷新后再试")
}

func (s *Server) saveTodo(c *gin.Context) {
	var request struct {
		Content     *string `json:"content"`
		ExpectedSHA string  `json:"expectedSha"`
		Message     string  `json:"message"`
	}
	if err := decodeTodoJSON(c, &request, 520<<10); err != nil || request.Content == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "TODO.md 内容请求无效"})
		return
	}
	doc, err := s.todo.SaveRaw(c.Request.Context(), *request.Content, request.ExpectedSHA, request.Message)
	writeTodoResult(c, doc, err, "TODO.md 已被其他端更新，请刷新后再保存")
}

func decodeTodoJSON(c *gin.Context, dst any, limit int64) error {
	var raw json.RawMessage
	if err := decodeJSON(c, &raw, limit); err != nil {
		return err
	}
	// encoding/json replaces invalid UTF-8 with U+FFFD when decoding strings.
	if !utf8.Valid(raw) {
		return todo.ErrInvalidContent
	}
	return json.Unmarshal(raw, dst)
}

func writeTodoResult(c *gin.Context, doc *todo.Document, err error, conflictMessage string) {
	switch {
	case err == nil:
		c.Header("ETag", strconv.Quote(doc.SHA))
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, doc)
	case errors.Is(err, todo.ErrConflict):
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusConflict, gin.H{"error": conflictMessage, "latest": doc})
	case errors.Is(err, todo.ErrInvalidContent):
		c.JSON(http.StatusBadRequest, gin.H{"error": "TODO.md 内容必须为 UTF-8 且不能超过 512 KiB"})
	case errors.Is(err, todo.ErrInvalidOperation):
		c.JSON(http.StatusBadRequest, gin.H{"error": "TODO.md 操作请求无效"})
	case errors.Is(err, todo.ErrTargetNotFound):
		c.JSON(http.StatusBadRequest, gin.H{"error": "TODO.md 未找到匹配的任务"})
	case errors.Is(err, todo.ErrDocumentNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "TODO.md 不存在"})
	default:
		log.Printf("todo: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "TODO.md 操作失败"})
	}
}
