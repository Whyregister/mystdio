package api

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/synmensis"
)

func (s *Server) settingsClaim(c *gin.Context) (session, bool) {
	claim, valid := s.readSession(c, settingsCookie)
	device := currentDevice(c)
	return claim, valid && s.auth.adminConfigured && device.ID != "" && claim.DeviceID == device.ID
}

func (s *Server) requireSettingsAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := s.settingsClaim(c); !ok {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "需要输入管理员密码解锁设置面板", "code": "SETTINGS_LOCKED"})
			return
		}
		c.Next()
	}
}

func (s *Server) settingsStatus(c *gin.Context) {
	claim, unlocked := s.settingsClaim(c)
	var expires int64
	if unlocked {
		expires = claim.Exp
	}
	c.JSON(http.StatusOK, gin.H{"unlocked": unlocked, "passwordConfigured": s.auth.adminConfigured, "expiresAt": expires})
}

func (s *Server) unlockSettings(c *gin.Context) {
	if !s.auth.adminConfigured || currentDevice(c).ID == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "请配置 ADMIN_PASSWORD 并登录设备后解锁设置"})
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(c, &body, 8192); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供管理员密码"})
		return
	}
	if !s.passwordMatches(body.Password) {
		c.JSON(http.StatusForbidden, gin.H{"error": "管理员密码错误"})
		return
	}
	exp := s.setSession(c, settingsCookie, currentDevice(c).ID, settingsLifetime)
	c.JSON(http.StatusOK, gin.H{"unlocked": true, "passwordConfigured": true, "expiresAt": exp})
}

func (s *Server) lockSettings(c *gin.Context) {
	s.clearSession(c, settingsCookie)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) listDevices(c *gin.Context) {
	items, err := s.store.Devices(c.Request.Context())
	if err != nil {
		authFailure(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "currentDeviceId": currentDevice(c).ID})
}

func (s *Server) createDevice(c *gin.Context) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(c, &body, 8192); err != nil || !validDeviceName(strings.TrimSpace(body.Name)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供有效设备名称"})
		return
	}
	device, key, err := newDevice(strings.TrimSpace(body.Name))
	if err != nil {
		authFailure(c)
		return
	}
	token, err := randomKey(32)
	if err != nil {
		authFailure(c)
		return
	}
	origin := s.proxy.requestOrigin(c)
	if !synmensis.ValidPublicURL(origin) {
		origin = s.publicBaseURL(c)
	}
	link, err := url.Parse(origin)
	if err != nil || !synmensis.ValidPublicURL(origin) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请配置有效的公开站点地址"})
		return
	}
	link.Path, link.RawQuery = "/", url.Values{"pair": {token}}.Encode()
	expires := time.Now().Add(5 * time.Minute).Unix()
	if err := s.store.CreateDevicePairing(c.Request.Context(), device, keyHash(key), keyHash(token), expires); err != nil {
		authFailure(c)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"device": device, "deviceKey": key, "pairingToken": token, "pairingUrl": link.String(), "pairingExpiresAt": expires})
}

func (s *Server) listOAuthTokens(c *gin.Context) {
	items, err := s.store.ListOAuthTokens(c.Request.Context())
	if err != nil {
		authFailure(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (s *Server) revokeOAuthToken(c *gin.Context) {
	err := s.store.RevokeOAuthTokenByID(c.Request.Context(), c.Param("id"), time.Now().Unix())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到 MCP 授权"})
	case err != nil:
		authFailure(c)
	default:
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func (s *Server) revokeDevice(c *gin.Context) {
	ctx := c.Request.Context()
	id := c.Param("id")
	revoked, err := s.store.RevokeDevice(ctx, id, time.Now().Unix())
	if err != nil {
		authFailure(c)
		return
	}
	if !revoked {
		if _, err := s.store.DeviceByID(ctx, id); errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "有效设备不存在"})
		} else if err != nil {
			authFailure(c)
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "至少保留一台有效设备"})
		}
		return
	}
	if id == currentDevice(c).ID {
		s.clearSession(c, deviceCookie)
		s.clearSession(c, settingsCookie)
	}
	c.JSON(http.StatusOK, gin.H{"revoked": id})
}

func (s *Server) getPolicy(c *gin.Context) {
	if policy, ok := s.policy(c); ok {
		c.JSON(http.StatusOK, policy)
	}
}

func (s *Server) savePolicy(c *gin.Context) {
	policy, ok := s.policy(c)
	if !ok {
		return
	}
	if err := decodeJSON(c, &policy, 32<<10); err != nil || policy.Validate() != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "权限配置无效，文档字数上限须在 2000–50000 之间"})
		return
	}
	if err := s.knowledge.SavePolicy(c.Request.Context(), policy); err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, policy)
}

func (s *Server) indexStatus(c *gin.Context) {
	if _, ok := s.policy(c); !ok {
		return
	}
	status, err := s.knowledge.IndexStatus(c.Request.Context())
	if err != nil {
		knowledgeError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, status)
}
