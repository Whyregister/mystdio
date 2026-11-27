package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mystdio-deck/internal/db"
	"mystdio-deck/internal/icons"
	"mystdio-deck/internal/monitor"
	"mystdio-deck/internal/targethttp"
	"mystdio-deck/internal/translate"
)

type Server struct {
	store       *db.Store
	collector   *monitor.Collector
	services    *monitor.Services
	icons       *icons.Manager
	translate   *translate.Service
	staticDir   string
	iconDir     string
	authEnabled bool
	adminHash   [sha256.Size]byte
}

func NewServer(store *db.Store, collector *monitor.Collector, iconMgr *icons.Manager, transSvc *translate.Service, staticDir, iconDir string) *Server {
	password := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	return &Server{
		store:       store,
		collector:   collector,
		services:    monitor.NewServices(),
		icons:       iconMgr,
		translate:   transSvc,
		staticDir:   staticDir,
		iconDir:     iconDir,
		authEnabled: password != "",
		adminHash:   sha256.Sum256([]byte(password)),
	}
}

func (s *Server) Router() *gin.Engine {
	r := gin.Default()
	// Rate limits use the connection IP, so untrusted forwarding headers cannot change it.
	if err := r.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	r.Use(corsMiddleware())

	r.GET("/uploads/icons/:filename", s.serveIcon)
	r.HEAD("/uploads/icons/:filename", s.serveIcon)

	apiGroup := r.Group("/api")
	{
		apiGroup.GET("/health", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"status": "ok", "authEnabled": s.authEnabled})
		})

		// Apps CRUD + Dock recents
		apiGroup.GET("/apps", s.listApps)
		apiGroup.POST("/apps", s.requireAdmin(), s.createApp)
		apiGroup.PUT("/apps/:id", s.requireAdmin(), s.updateApp)
		apiGroup.DELETE("/apps/:id", s.requireAdmin(), s.deleteApp)
		apiGroup.POST("/apps/:id/open", rateLimit(120), s.recordOpen)
		apiGroup.POST("/apps/:id/pin", s.requireAdmin(), s.togglePin)
		apiGroup.POST("/apps/:id/clear-recent", s.clearRecent)

		// Server monitor & service status check
		apiGroup.GET("/monitor/system", s.systemMetrics)
		apiGroup.GET("/monitor/services", rateLimit(60), s.serviceStatus)

		// 4-tier icon endpoints
		apiGroup.POST("/icons/fetch", rateLimit(20), s.requireAdmin(), s.fetchIcon)
		apiGroup.GET("/icons/search", s.searchIcons)
		apiGroup.POST("/icons/cache", rateLimit(20), s.requireAdmin(), s.cacheLibraryIcon)
		apiGroup.POST("/icons/upload", rateLimit(20), s.requireAdmin(), s.uploadIcon)

		// Youdao Translate widget endpoint
		apiGroup.POST("/translate", rateLimit(30), s.handleTranslate)
	}

	// Serve built Vue SPA if present
	if s.staticDir != "" {
		if _, err := os.Stat(filepath.Join(s.staticDir, "index.html")); err == nil {
			r.Static("/assets", filepath.Join(s.staticDir, "assets"))
			r.NoRoute(func(c *gin.Context) {
				if c.Request.URL.Path == "/uploads/icons" || strings.HasPrefix(c.Request.URL.Path, "/uploads/icons/") {
					c.Status(http.StatusNotFound)
					return
				}
				if strings.HasPrefix(c.Request.URL.Path, "/api/") {
					c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
					return
				}
				filePath := filepath.Join(s.staticDir, filepath.Clean(c.Request.URL.Path))
				if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
					c.File(filePath)
					return
				}
				c.File(filepath.Join(s.staticDir, "index.html"))
			})
		}
	}

	return r
}

func (s *Server) requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !s.authEnabled {
			c.Next()
			return
		}
		token := sha256.Sum256([]byte(strings.TrimSpace(c.GetHeader("X-Admin-Password"))))
		if subtle.ConstantTimeCompare(token[:], s.adminHash[:]) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "需要管理员密码才能编辑"})
			return
		}
		c.Next()
	}
}

func (s *Server) listApps(c *gin.Context) {
	apps, err := s.store.ListApps()
	if err != nil {
		writeStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": apps})
}

func (s *Server) createApp(c *gin.Context) {
	var body db.AppItem
	if err := decodeJSON(c, &body, 4<<20); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的应用数据"})
		return
	}
	if err := validateAppFields(body.EditableFields()); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	created, err := s.store.CreateApp(body)
	if err != nil {
		writeStoreError(c, err)
		return
	}
	s.services.Invalidate()
	c.JSON(http.StatusCreated, created)
}

func (s *Server) updateApp(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var body *db.AppPatch
	if err := decodeJSON(c, &body, 4<<20); err != nil || body == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的应用数据"})
		return
	}
	if err := validateAppFields(*body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated, err := s.store.PatchApp(id, *body)
	if err != nil {
		writeStoreError(c, err)
		return
	}
	s.services.Invalidate()
	c.JSON(http.StatusOK, updated)
}

func (s *Server) deleteApp(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := s.store.DeleteApp(id); err != nil {
		writeStoreError(c, err)
		return
	}
	s.services.Invalidate()
	c.JSON(http.StatusOK, gin.H{"deleted": id})
}

func (s *Server) recordOpen(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	updated, err := s.store.RecordOpen(id)
	if err != nil {
		writeStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (s *Server) togglePin(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var body struct {
		Pinned *bool `json:"pinned"`
	}
	if err := decodeJSON(c, &body, 1024); err != nil || body.Pinned == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的 pinned 值"})
		return
	}
	updated, err := s.store.TogglePin(id, *body.Pinned)
	if err != nil {
		writeStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (s *Server) clearRecent(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	updated, err := s.store.ClearRecent(id)
	if err != nil {
		writeStoreError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func writeStoreError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "应用不存在"})
		return
	}
	log.Printf("database: %v", err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "数据库操作失败"})
}

func (s *Server) systemMetrics(c *gin.Context) {
	c.JSON(http.StatusOK, s.collector.Latest())
}

func (s *Server) serviceStatus(c *gin.Context) {
	items, err := s.services.Statuses(c.Request.Context(), s.monitorTargets)
	if err != nil {
		if c.Request.Context().Err() == nil {
			writeStoreError(c, err)
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) monitorTargets() ([]monitor.Target, error) {
	apps, err := s.store.ListApps()
	if err != nil {
		return nil, err
	}
	targets := make([]monitor.Target, 0, len(apps))
	for _, a := range apps {
		if a.Monitor {
			targets = append(targets, monitor.Target{ID: a.ID, Title: a.Title, URL: a.URL})
		}
	}
	return targets, nil
}

func (s *Server) fetchIcon(c *gin.Context) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(c, &body, 32<<10); err != nil || len(body.URL) > maxURLBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效网址"})
		return
	}
	u, err := icons.ParseSiteURL(body.URL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效网址"})
		return
	}
	res, err := s.icons.FetchFromSite(u.String())
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func (s *Server) searchIcons(c *gin.Context) {
	q := c.Query("q")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "36"))
	items := s.icons.SearchLibrary(q, limit)
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) cacheLibraryIcon(c *gin.Context) {
	var body struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(c, &body, 32<<10); err != nil || len(body.URL) > maxURLBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供图标 URL"})
		return
	}
	u, err := targethttp.ParseURL(body.URL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效的图标 URL"})
		return
	}
	localPath, err := s.icons.DownloadAndCache(u.String())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法下载并缓存该图标"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"iconType": "local", "iconValue": localPath})
}

func (s *Server) uploadIcon(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, icons.MaxIconBytes+(64<<10))
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请选择要上传的图标文件"})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, icons.MaxIconBytes+1))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "图标读取失败"})
		return
	}
	localPath, err := s.icons.SaveBytes(data)
	if errors.Is(err, icons.ErrInvalidIcon) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "图标格式不受支持、内容不安全或超过 2 MiB"})
		return
	}
	if err != nil {
		log.Printf("save icon: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "图标保存失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"iconType": "local", "iconValue": localPath})
}

func (s *Server) serveIcon(c *gin.Context) {
	icons.ServeFile(c.Writer, c.Request, s.iconDir, c.Param("filename"))
}

func (s *Server) handleTranslate(c *gin.Context) {
	var req translate.Request
	if err := decodeJSON(c, &req, 64<<10); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入要翻译的内容"})
		return
	}
	res, err := s.translate.Translate(req)
	if errors.Is(err, translate.ErrInvalidRequest) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, res)
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, X-Admin-Password")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
