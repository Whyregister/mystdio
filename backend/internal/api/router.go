package api

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"mystdio-deck/internal/db"
	"mystdio-deck/internal/icons"
	"mystdio-deck/internal/monitor"
	"mystdio-deck/internal/synmensis"
	"mystdio-deck/internal/targethttp"
	"mystdio-deck/internal/todo"
	"mystdio-deck/internal/translate"
)

type Server struct {
	store             *db.Store
	collector         *monitor.Collector
	services          *monitor.Services
	icons             *icons.Manager
	translate         *translate.Service
	todo              *todo.Service
	afflatus          *todo.AfflatusService
	ssq               *ssqService
	staticDir         string
	iconDir           string
	auth              authConfig
	proxy             proxyTrust
	oauthMetadataHTTP *http.Client
	knowledge         *synmensis.Engine
	initErr           error
}

func NewServer(store *db.Store, collector *monitor.Collector, iconMgr *icons.Manager, transSvc *translate.Service, staticDir, iconDir string, todoSvc *todo.Service, afflatus *todo.AfflatusService, repositories ...synmensis.RepoStore) *Server {
	server := &Server{
		store:             store,
		collector:         collector,
		services:          monitor.NewServices(),
		icons:             iconMgr,
		translate:         transSvc,
		todo:              todoSvc,
		afflatus:          afflatus,
		ssq:               newSsqService(),
		oauthMetadataHTTP: newOAuthMetadataHTTP(),
		staticDir:         staticDir,
		iconDir:           iconDir,
	}
	server.auth, server.initErr = newAuth(store)
	if store == nil || server.initErr != nil {
		return server
	}
	var repo synmensis.RepoStore
	if len(repositories) > 0 {
		repo = repositories[0]
	} else {
		repo, server.initErr = synmensis.ConfiguredStore(filepath.Dir(iconDir))
	}
	if server.initErr == nil {
		server.knowledge, server.initErr = synmensis.NewEngine(repo, store)
		if server.initErr == nil {
			if server.todo == nil {
				server.todo = todo.NewRepoService(server.knowledge)
			}
			if server.afflatus == nil {
				server.afflatus = todo.NewRepoAfflatusService(server.knowledge)
			}
		}
	}
	return server
}

func (s *Server) InitError() error { return s.initErr }

func (s *Server) StartIndex(ctx context.Context) {
	if s.knowledge != nil {
		go s.knowledge.RunSync(ctx)
	}
}

func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) {
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "服务内部错误"})
	}))
	if err := s.proxy.configure(r); err != nil {
		panic("invalid TRUSTED_PROXIES configuration")
	}
	r.Use(s.proxy.corsMiddleware())
	r.GET("/api/health", s.health)
	r.GET("/api/gpt/openapi.json", s.gptOpenAPI)
	r.GET("/api/auth/me", s.me)
	r.POST("/api/auth/bootstrap", s.bootstrapAvailable, rateLimit(5), s.bootstrap)
	r.POST("/api/auth/device-login", rateLimit(10), s.deviceLogin)
	r.POST("/api/auth/logout", s.logout)
	s.mountRemoteMCP(r)

	gpt := r.Group("/api/gpt", rateLimit(60), s.requireGPTAuth())
	gpt.GET("/index", s.gptIndex)
	gpt.GET("/search", func(c *gin.Context) { s.search(c, true) })
	gpt.GET("/doc", s.gptDoc)
	gpt.POST("/inbox", s.gptInbox)

	r.GET("/uploads/icons/:filename", s.requireDevice(), s.serveIcon)
	r.HEAD("/uploads/icons/:filename", s.requireDevice(), s.serveIcon)

	apiGroup := r.Group("/api", s.requireDevice())
	{
		knowledge := apiGroup.Group("/synmensis")
		knowledge.GET("/tree", s.webTree)
		knowledge.GET("/search", func(c *gin.Context) { s.search(c, false) })
		knowledge.POST("/sync", rateLimit(10), func(c *gin.Context) { s.syncIndex(c, false) })
		knowledge.Match([]string{"GET", "POST", "PUT", "DELETE"}, "/doc", s.webDoc)
		knowledge.GET("/reviews", s.listReviews)
		knowledge.GET("/reviews/detail", s.reviewDetail)
		knowledge.POST("/reviews/decide", s.decideReview)
		knowledge.POST("/quick-note", s.quickNote)

		settings := apiGroup.Group("/settings")
		settings.GET("/status", s.settingsStatus)
		settings.POST("/unlock", rateLimit(5), s.unlockSettings)
		settings.POST("/lock", s.lockSettings)
		admin := settings.Group("", s.requireSettingsAdmin())
		admin.GET("/devices", s.listDevices)
		admin.POST("/devices", s.createDevice)
		admin.DELETE("/devices/:id", s.revokeDevice)
		admin.GET("/oauth-tokens", s.listOAuthTokens)
		admin.DELETE("/oauth-tokens/:id", s.revokeOAuthToken)
		admin.GET("/policy", s.getPolicy)
		admin.PUT("/policy", s.savePolicy)
		admin.GET("/index-status", s.indexStatus)
		admin.POST("/index-rebuild", rateLimit(5), func(c *gin.Context) { s.syncIndex(c, true) })

		// Apps CRUD + Dock recents
		apiGroup.GET("/apps", s.listApps)
		apiGroup.POST("/apps", s.createApp)
		apiGroup.PUT("/apps/:id", s.updateApp)
		apiGroup.DELETE("/apps/:id", s.deleteApp)
		apiGroup.POST("/apps/:id/open", rateLimit(120), s.recordOpen)
		apiGroup.POST("/apps/:id/pin", s.togglePin)
		apiGroup.POST("/apps/:id/clear-recent", s.clearRecent)

		// Server monitor & service status check
		apiGroup.GET("/monitor/system", s.systemMetrics)
		apiGroup.GET("/monitor/services", rateLimit(60), s.serviceStatus)
		apiGroup.GET("/lottery/ssq/latest", s.latestSsqDraw)

		// 4-tier icon endpoints
		apiGroup.POST("/icons/fetch", rateLimit(20), s.fetchIcon)
		apiGroup.GET("/icons/search", s.searchIcons)
		apiGroup.POST("/icons/cache", rateLimit(20), s.cacheLibraryIcon)
		apiGroup.POST("/icons/upload", rateLimit(20), s.uploadIcon)

		// Youdao Translate widget endpoint
		apiGroup.POST("/translate", rateLimit(30), s.handleTranslate)

		apiGroup.GET("/todo", s.getTodo)
		apiGroup.POST("/todo/ops", rateLimit(60), s.applyTodoOps)
		apiGroup.PUT("/todo", rateLimit(60), s.saveTodo)

		apiGroup.GET("/afflatus", rateLimit(60), s.listAfflatus)
		apiGroup.GET("/afflatus/file", rateLimit(60), s.readAfflatus)
		apiGroup.POST("/afflatus/file", rateLimit(60), s.writeAfflatus)
		apiGroup.PUT("/afflatus/file", rateLimit(60), s.writeAfflatus)
		apiGroup.DELETE("/afflatus/file", rateLimit(60), s.deleteAfflatus)
	}

	// Serve built Vue SPA if present
	if s.staticDir == "" {
		return r
	}
	staticRoot, err := filepath.Abs(s.staticDir)
	if err != nil {
		return r
	}
	staticRoot, err = filepath.EvalSymlinks(staticRoot)
	if err != nil {
		return r
	}
	indexPath := resolveStaticFile(staticRoot, "index.html")
	if indexPath == "" {
		return r
	}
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
		name := strings.TrimPrefix(path.Clean("/"+c.Request.URL.Path), "/")
		if filePath := resolveStaticFile(staticRoot, name); filePath != "" {
			c.File(filePath)
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.File(indexPath)
	})

	return r
}

func resolveStaticFile(root, name string) string {
	localName, err := filepath.Localize(name)
	if err != nil {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(root, localName))
	if err != nil {
		return ""
	}
	// A deployed symlink can point outside the SPA directory.
	relative, err := filepath.Rel(root, resolved)
	if err != nil || !filepath.IsLocal(relative) {
		return ""
	}
	if info, err := os.Stat(resolved); err == nil && info.Mode().IsRegular() {
		return resolved
	}
	return ""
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
	if enabled, _, _ := s.authState(c.Request.Context()); enabled {
		c.Header("Cache-Control", "private, no-store")
	}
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
