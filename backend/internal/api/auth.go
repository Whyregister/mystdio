package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/db"
)

const (
	deviceCookie     = "mystdio_device_session"
	settingsCookie   = "mystdio_settings_session"
	deviceContext    = "device"
	settingsLifetime = 20 * time.Minute
)

type authConfig struct {
	adminHash              [sha256.Size]byte
	adminConfigured        bool
	required               bool
	bootstrapKeyConfigured bool
	bootstrapVersion       string
	secret                 []byte
	deviceLifetime         time.Duration
}

func newAuth(store *db.Store) (authConfig, error) {
	password := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	bootstrap := strings.TrimSpace(os.Getenv("BOOTSTRAP_DEVICE_KEY"))
	auth := authConfig{
		adminHash: sha256.Sum256([]byte(password)), adminConfigured: password != "",
		required:               strings.EqualFold(strings.TrimSpace(os.Getenv("AUTH_REQUIRED")), "true") || password != "" || bootstrap != "",
		bootstrapKeyConfigured: bootstrap != "", deviceLifetime: 30 * 24 * time.Hour,
	}
	if days, err := strconv.Atoi(os.Getenv("DEVICE_SESSION_DAYS")); err == nil && days > 0 && days <= 3650 {
		auth.deviceLifetime = time.Duration(days) * 24 * time.Hour
	}
	if store == nil {
		return auth, nil
	}
	ctx := context.Background()
	if secret := os.Getenv("SESSION_SECRET"); secret != "" {
		auth.secret = []byte(secret)
	} else {
		random, err := randomKey(32)
		if err != nil {
			return auth, err
		}
		stored, err := store.InitSetting(ctx, "session_secret", random)
		if err != nil {
			return auth, err
		}
		auth.secret, err = base64.RawURLEncoding.DecodeString(stored)
		if err != nil || len(auth.secret) < 32 {
			return auth, errors.New("invalid stored session secret")
		}
	}
	if bootstrap != "" {
		version, err := randomKey(16)
		if err != nil {
			return auth, err
		}
		device := db.Device{ID: "bootstrap", Name: "Bootstrap 设备", KeyPrefix: keyPrefix(bootstrap), CreatedAt: time.Now().Unix()}
		if err := store.EnsureBootstrapDevice(ctx, device, keyHash(bootstrap), version); err != nil {
			return auth, err
		}
	}
	version, err := store.Setting(ctx, db.BootstrapSessionVersion)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return auth, err
	}
	auth.bootstrapVersion = version
	return auth, nil
}

func keyHash(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

func keyPrefix(key string) string {
	runes := []rune(key)
	// A configured short key must never be disclosed in its entirety.
	return string(runes[:min(8, max(0, len(runes)-1))])
}

func randomKey(size int) (string, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

type session struct {
	DeviceID string `json:"deviceId"`
	Exp      int64  `json:"exp"`
	Iat      int64  `json:"iat"`
	Version  string `json:"ver,omitempty"`
}

func (a authConfig) signature(kind, payload string) []byte {
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(kind + "." + payload))
	return mac.Sum(nil)
}

func (s *Server) setSession(c *gin.Context, name, deviceID string, lifetime time.Duration) int64 {
	now := time.Now()
	exp := now.Add(lifetime)
	claim := session{DeviceID: deviceID, Exp: exp.Unix(), Iat: now.Unix()}
	if deviceID == "bootstrap" {
		claim.Version = s.auth.bootstrapVersion
	}
	body, _ := json.Marshal(claim)
	payload := base64.RawURLEncoding.EncodeToString(body)
	s.sessionCookie(c, name, payload+"."+base64.RawURLEncoding.EncodeToString(s.auth.signature(name, payload)), int(lifetime.Seconds()), exp)
	return exp.Unix()
}

func (s *Server) sessionCookie(c *gin.Context, name, value string, age int, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, Expires: expires,
		Secure: s.proxy.isSecureRequest(c), HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

func (s *Server) clearSession(c *gin.Context, name string) {
	s.sessionCookie(c, name, "", -1, time.Unix(1, 0).UTC())
}

func (s *Server) readSession(c *gin.Context, name string) (session, bool) {
	var claim session
	cookie, err := c.Request.Cookie(name)
	if err != nil || len(s.auth.secret) == 0 || len(cookie.Value) > 2048 {
		return claim, false
	}
	payload, signature, ok := strings.Cut(cookie.Value, ".")
	if !ok {
		return claim, false
	}
	sign, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || !hmac.Equal(s.auth.signature(name, payload), sign) {
		return claim, false
	}
	data, err := base64.RawURLEncoding.DecodeString(payload)
	now := time.Now().Unix()
	if err != nil || json.Unmarshal(data, &claim) != nil || claim.DeviceID == "" || claim.Exp <= now || claim.Iat > now {
		return claim, false
	}
	if claim.DeviceID == "bootstrap" && claim.Version != s.auth.bootstrapVersion {
		return claim, false
	}
	return claim, true
}

func (s *Server) authState(ctx context.Context) (enabled, needsBootstrap bool, err error) {
	if s.store == nil {
		return s.auth.required, false, nil
	}
	total, active, err := s.store.DeviceCounts(ctx)
	return s.auth.required || total > 0, !s.auth.bootstrapKeyConfigured && s.auth.adminConfigured && active == 0, err
}

func (s *Server) activeDevice(c *gin.Context) (db.Device, bool, error) {
	claim, valid := s.readSession(c, deviceCookie)
	if !valid || s.store == nil {
		return db.Device{}, false, nil
	}
	ctx := c.Request.Context()
	device, err := s.store.DeviceByID(ctx, claim.DeviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Device{}, false, nil
	}
	if err != nil {
		return db.Device{}, false, err
	}
	now := time.Now().Unix()
	if device.LastUsedAt <= now-60 {
		if err := s.store.TouchDevice(ctx, device.ID, strings.ToValidUTF8(c.GetHeader("User-Agent"), ""), now); err != nil {
			return db.Device{}, false, err
		}
	}
	return device, true, nil
}

func currentDevice(c *gin.Context) db.Device {
	value, _ := c.Get(deviceContext)
	device, _ := value.(db.Device)
	return device
}

func (s *Server) requireDevice() gin.HandlerFunc {
	return func(c *gin.Context) {
		enabled, _, err := s.authState(c.Request.Context())
		if err != nil {
			authFailure(c)
			return
		}
		if enabled {
			device, ok, err := s.activeDevice(c)
			if err != nil {
				authFailure(c)
				return
			}
			if !ok {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "请使用设备密钥登录", "code": "DEVICE_REQUIRED"})
				return
			}
			c.Set(deviceContext, device)
		}
		c.Next()
	}
}

func authFailure(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "认证服务暂不可用"})
}

func (s *Server) health(c *gin.Context) {
	enabled, needs, err := s.authState(c.Request.Context())
	if err != nil || s.initErr != nil {
		authFailure(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "authEnabled": enabled, "needsBootstrap": needs})
}

func (s *Server) me(c *gin.Context) {
	enabled, needs, err := s.authState(c.Request.Context())
	if err != nil {
		authFailure(c)
		return
	}
	device, valid, err := s.activeDevice(c)
	if err != nil {
		authFailure(c)
		return
	}
	var public any
	if valid {
		public = gin.H{"id": device.ID, "name": device.Name, "keyPrefix": device.KeyPrefix}
		c.Set(deviceContext, device)
	}
	_, unlocked := s.settingsClaim(c)
	c.JSON(http.StatusOK, gin.H{"authEnabled": enabled, "authenticated": valid, "needsBootstrap": needs, "device": public, "settingsUnlocked": unlocked})
}

func validDeviceName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 100 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func newDevice(name string) (db.Device, string, error) {
	id, err := randomKey(18)
	if err != nil {
		return db.Device{}, "", err
	}
	key, err := randomKey(32)
	if err != nil {
		return db.Device{}, "", err
	}
	return db.Device{ID: id, Name: name, KeyPrefix: keyPrefix(key), CreatedAt: time.Now().Unix()}, key, nil
}

func (s *Server) passwordMatches(password string) bool {
	hash := sha256.Sum256([]byte(strings.TrimSpace(password)))
	return s.auth.adminConfigured && subtle.ConstantTimeCompare(hash[:], s.auth.adminHash[:]) == 1
}

func (s *Server) bootstrapAvailable(c *gin.Context) {
	_, needs, err := s.authState(c.Request.Context())
	if err != nil {
		authFailure(c)
		return
	}
	if !needs {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "首台设备初始化已关闭"})
		return
	}
	c.Next()
}

func (s *Server) bootstrap(c *gin.Context) {
	var body struct {
		DeviceName string `json:"deviceName"`
		Password   string `json:"password"`
	}
	if err := decodeJSON(c, &body, 8192); err != nil || !validDeviceName(strings.TrimSpace(body.DeviceName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供设备名称和管理员密码"})
		return
	}
	if !s.passwordMatches(body.Password) {
		c.JSON(http.StatusForbidden, gin.H{"error": "管理员密码错误"})
		return
	}
	device, key, err := newDevice(strings.TrimSpace(body.DeviceName))
	if err != nil {
		authFailure(c)
		return
	}
	device.LastUsedAt, device.UserAgent = device.CreatedAt, c.Request.UserAgent()
	created, err := s.store.BootstrapDevice(c.Request.Context(), device, keyHash(key))
	if err != nil {
		authFailure(c)
		return
	}
	if !created {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "首台设备初始化已关闭"})
		return
	}
	s.clearSession(c, settingsCookie)
	s.setSession(c, deviceCookie, device.ID, s.auth.deviceLifetime)
	c.JSON(http.StatusCreated, gin.H{"device": device, "deviceKey": key})
}

func (s *Server) deviceLogin(c *gin.Context) {
	var body struct {
		DeviceKey    string `json:"deviceKey"`
		PairingToken string `json:"pairingToken"`
	}
	if err := decodeJSON(c, &body, 8192); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "登录请求无效"})
		return
	}
	key, token := strings.TrimSpace(body.DeviceKey), strings.TrimSpace(body.PairingToken)
	if (key == "") == (token == "") || s.store == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请提供设备密钥或配对令牌"})
		return
	}
	ctx := c.Request.Context()
	now := time.Now().Unix()
	var device db.Device
	var err error
	if key != "" {
		device, err = s.store.DeviceByHash(ctx, keyHash(key))
	} else {
		device, err = s.store.ConsumePairing(ctx, keyHash(token), now)
	}
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "设备密钥或配对令牌无效"})
		return
	}
	if err != nil {
		authFailure(c)
		return
	}
	_ = s.store.TouchDevice(ctx, device.ID, c.Request.UserAgent(), now)
	s.clearSession(c, settingsCookie)
	s.setSession(c, deviceCookie, device.ID, s.auth.deviceLifetime)
	c.JSON(http.StatusOK, gin.H{"device": device})
}

func (s *Server) logout(c *gin.Context) {
	s.clearSession(c, deviceCookie)
	s.clearSession(c, settingsCookie)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
