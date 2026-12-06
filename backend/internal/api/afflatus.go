package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"mystdio-deck/internal/todo"
)

func (s *Server) listAfflatus(c *gin.Context) {
	list, err := s.afflatus.List(c.Request.Context())
	writeAfflatusResult(c, list, err, http.StatusOK)
}

func (s *Server) readAfflatus(c *gin.Context) {
	doc, err := s.afflatus.Read(c.Request.Context(), c.Query("path"))
	writeAfflatusResult(c, doc, err, http.StatusOK)
}

func (s *Server) writeAfflatus(c *gin.Context) {
	var input struct {
		Content     *string `json:"content"`
		ExpectedSHA string  `json:"expectedSha"`
	}
	create := c.Request.Method == http.MethodPost
	// A JSON escape can occupy six bytes per byte in the decoded text.
	if err := decodeTodoJSON(c, &input, 6*todo.MaxAfflatusBytes+4096); err != nil ||
		input.Content == nil || create != (input.ExpectedSHA == "") {
		writeAfflatusResult(c, nil, todo.ErrInvalidOperation, http.StatusBadRequest)
		return
	}
	status := http.StatusOK
	if create {
		status = http.StatusCreated
	}
	doc, err := s.afflatus.Write(c.Request.Context(), c.Query("path"), *input.Content, input.ExpectedSHA)
	writeAfflatusResult(c, doc, err, status)
}

func (s *Server) deleteAfflatus(c *gin.Context) {
	var input struct {
		ExpectedSHA string `json:"expectedSha"`
	}
	if err := decodeTodoJSON(c, &input, 4096); err != nil {
		writeAfflatusResult(c, nil, todo.ErrInvalidOperation, http.StatusBadRequest)
		return
	}
	err := s.afflatus.Delete(c.Request.Context(), c.Query("path"), input.ExpectedSHA)
	writeAfflatusResult(c, gin.H{"ok": true}, err, http.StatusOK)
}

func writeAfflatusResult(c *gin.Context, result any, err error, status int) {
	c.Header("Cache-Control", "no-store")
	switch {
	case err == nil:
		c.JSON(status, result)
	case errors.Is(err, todo.ErrInvalidOperation):
		c.JSON(http.StatusBadRequest, gin.H{"error": "灵感文件名或请求无效"})
	case errors.Is(err, todo.ErrInvalidContent):
		c.JSON(http.StatusBadRequest, gin.H{"error": "灵感内容须为 UTF-8，大小上限为 2 MiB"})
	case errors.Is(err, todo.ErrDocumentNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "找不到这份灵感或它所在的目录"})
	case errors.Is(err, todo.ErrConflict):
		message := "这份灵感已在别处更新，请重新打开后再操作"
		if c.Request.Method == http.MethodPost {
			message = "同名灵感已存在，请换一个名称"
		}
		c.JSON(http.StatusConflict, gin.H{"error": message})
	default:
		log.Printf("afflatus: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "灵感文件操作失败，请检查存储连接后重试"})
	}
}
