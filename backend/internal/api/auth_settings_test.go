package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func responseCookie(t *testing.T, response *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	t.Fatalf("response %d is missing the %s cookie", response.Code, name)
	return nil
}

func exchange(r http.Handler, method, path, body string, headers map[string]string, remote string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if remote != "" {
		req.RemoteAddr = remote
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func resetAuthEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"AUTH_REQUIRED", "BOOTSTRAP_DEVICE_KEY", "SESSION_SECRET", "GPT_API_KEY", "GPT_ALLOW_DAILY", "PUBLIC_BASE_URL", "CORS_ALLOWED_ORIGINS", "DEVICE_SESSION_DAYS"} {
		t.Setenv(key, "")
	}
	t.Setenv("ADMIN_PASSWORD", "test-admin-secret")
	t.Setenv("TRUSTED_PROXIES", "127.0.0.1,::1/128")
}

const bootstrapBody = `{"deviceName":"first device","password":"test-admin-secret"}`
const unlockBody = `{"password":"test-admin-secret"}`

type issuedDevice struct {
	Device                              struct{ ID, Name, KeyPrefix string }
	DeviceKey, PairingToken, PairingURL string
	PairingExpiresAt                    int64
}

func unlockCookie(t *testing.T, r http.Handler, device *http.Cookie) *http.Cookie {
	t.Helper()
	w := requestJSON(r, "POST", "/api/settings/unlock", unlockBody, device)
	responseAs[map[string]any](t, w, 200)
	cookie := responseCookie(t, w, settingsCookie)
	if !cookie.HttpOnly || cookie.Path != "/" || cookie.MaxAge != 1200 || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("incorrect settings cookie attributes")
	}
	return cookie
}

func TestDeviceBootstrapPairingRevocationAndSettingsIsolation(t *testing.T) {
	resetAuthEnv(t)
	server, store := testServer(t, true)
	router := server.Router()
	for _, name := range []string{
		"/api/apps", "/api/todo", "/api/afflatus", "/api/monitor/system", "/api/monitor/services",
		"/api/lottery/ssq/latest", "/api/icons/search", "/api/synmensis/tree", "/api/settings/status", "/uploads/icons/private.png",
	} {
		responseAs[map[string]any](t, requestJSON(router, "GET", name, "", nil), 401)
	}
	health := responseAs[map[string]any](t, requestJSON(router, "GET", "/api/health", "", nil), 200)
	if health["authEnabled"] != true || health["needsBootstrap"] != true {
		t.Fatalf("health = %v", health)
	}
	w := exchange(router, "POST", "/api/auth/bootstrap", bootstrapBody, map[string]string{"X-Forwarded-Proto": "https"}, "127.0.0.1:5000")
	first := responseAs[issuedDevice](t, w, 201)
	device := responseCookie(t, w, deviceCookie)
	if !device.HttpOnly || !device.Secure || device.MaxAge != 30*86400 || device.Path != "/" || device.SameSite != http.SameSiteLaxMode {
		t.Fatal("incorrect device cookie attributes")
	}
	var storedHash string
	if err := store.DB.QueryRow("SELECT key_hash FROM device_keys WHERE id=?", first.Device.ID).Scan(&storedHash); err != nil || storedHash != keyHash(first.DeviceKey) || storedHash == first.DeviceKey {
		t.Fatalf("missing hashed device key: %v", err)
	}
	responseAs[map[string]any](t, requestJSON(router, "POST", "/api/auth/bootstrap", bootstrapBody, nil), 403)
	for _, path := range []string{"/api/apps", "/api/todo", "/api/synmensis/tree", "/api/settings/status"} {
		responseAs[map[string]any](t, requestJSON(router, "GET", path, "", device), 200)
	}
	state := responseAs[map[string]any](t, requestJSON(router, "GET", "/api/auth/me", "", device), 200)
	if state["authenticated"] != true || state["settingsUnlocked"] != false || state["needsBootstrap"] != false {
		t.Fatalf("me=%v", state)
	}
	login := loginCookie(t, router, first.DeviceKey)
	responseAs[map[string]any](t, requestJSON(router, "GET", "/api/settings/devices", "", login), 403)
	responseAs[map[string]any](t, requestJSON(router, "PUT", "/api/settings/policy", "{}", login), 403)
	settings := unlockCookie(t, router, login)
	responseAs[map[string]any](t, requestJSON(router, "GET", "/api/settings/devices", "", settings), 401)
	created := exchange(router, "POST", "http://deck.example/api/settings/devices", `{"name":"second device"}`, map[string]string{"X-Forwarded-Proto": "https"}, "127.0.0.1:3663", login, settings)
	second := responseAs[issuedDevice](t, created, 201)
	if second.DeviceKey == "" || second.PairingToken == "" || !strings.HasPrefix(second.PairingURL, "https://deck.example/?pair=") ||
		second.PairingExpiresAt < time.Now().Unix()+290 {
		t.Fatal("incorrect pairing response")
	}
	if err := store.DB.QueryRow("SELECT token_hash FROM device_pairings WHERE device_id=?", second.Device.ID).Scan(&storedHash); err != nil || storedHash != keyHash(second.PairingToken) {
		t.Fatalf("missing pairing token hash: %v", err)
	}
	body := fmt.Sprintf(`{"pairingToken":%q}`, second.PairingToken)
	results := make(chan *httptest.ResponseRecorder, 2)
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			results <- requestJSON(router, "POST", "/api/auth/device-login", body, nil)
		}()
	}
	workers.Wait()
	close(results)
	var paired *http.Cookie
	denied := 0
	for response := range results {
		if response.Code == 200 {
			paired = responseCookie(t, response, deviceCookie)
		}
		if response.Code == 401 {
			denied++
		}
	}
	if paired == nil || denied != 1 {
		t.Fatal("pairing was not consumed exactly once")
	}
	responseAs[map[string]any](t, exchange(router, "GET", "/api/settings/devices", "", nil, "", paired, settings), 403)
	responseAs[map[string]any](t, exchange(router, "DELETE", "/api/settings/devices/"+second.Device.ID, "", nil, "", login, settings), 200)
	responseAs[map[string]any](t, requestJSON(router, "GET", "/api/apps", "", paired), 401)
	responseAs[map[string]any](t, exchange(router, "DELETE", "/api/settings/devices/"+first.Device.ID, "", nil, "", login, settings), 400)
	list := exchange(router, "GET", "/api/settings/devices", "", nil, "", login, settings)
	responseAs[map[string]any](t, list, 200)
	for _, secret := range []string{first.DeviceKey, second.DeviceKey, second.PairingToken, storedHash, "test-admin-secret"} {
		if strings.Contains(list.Body.String(), secret) {
			t.Fatal("device listing leaked a secret")
		}
	}
	w = exchange(router, "POST", "/api/settings/lock", "", nil, "", login, settings)
	if responseCookie(t, w, settingsCookie).MaxAge >= 0 {
		t.Fatal("lock did not clear settings cookie")
	}
	w = exchange(router, "POST", "/api/auth/logout", "", nil, "", login, settings)
	if responseCookie(t, w, settingsCookie).MaxAge >= 0 || responseCookie(t, w, deviceCookie).MaxAge >= 0 {
		t.Fatal("logout did not clear both cookies")
	}
}

func TestAuthLimitsAndProxyTrust(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://allowed.example")
	server, _ := testServer(t, true)
	router := server.Router()
	loginBody := fmt.Sprintf(`{"deviceKey":%q}`, testDeviceKey)
	w := exchange(router, "POST", "/api/auth/device-login", loginBody, map[string]string{"X-Forwarded-Proto": "https"}, "198.51.100.5:3344")
	responseAs[map[string]any](t, w, 200)
	device := responseCookie(t, w, deviceCookie)
	if device.Secure {
		t.Fatal("untrusted proxy set Secure")
	}
	l := "/api/settings/unlock"
	for i := 0; i < 5; i++ {
		responseAs[map[string]any](t, exchange(router, "POST", l, `{"password":"bad"}`, nil, "198.51.100.6:3344", device), 403)
	}
	responseAs[map[string]any](t, exchange(router, "POST", l, unlockBody, map[string]string{"X-Forwarded-For": "198.51.100.7"}, "198.51.100.6:3344", device), 429)
	responseAs[map[string]any](t, exchange(router, "POST", l, unlockBody, map[string]string{"X-Forwarded-For": "198.51.100.7"}, "127.0.0.1:3344", device), 200)
	for i := 0; i < 10; i++ {
		responseAs[map[string]any](t, exchange(router, "POST", "/api/auth/device-login", `{"deviceKey":"bad"}`, nil, "198.51.100.8:3344"), 401)
	}
	responseAs[map[string]any](t, exchange(router, "POST", "/api/auth/device-login", loginBody, nil, "198.51.100.8:3344"), 429)
	cross := exchange(router, "POST", "/api/auth/logout", "", map[string]string{"Origin": "https://disallowed.example"}, "")
	if cross.Code != 403 || cross.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("disallowed origin escaped CORS")
	}
	allowed := exchange(router, "OPTIONS", "/api/settings/policy", "", map[string]string{"Origin": "https://allowed.example"}, "")
	if allowed.Code != 204 || allowed.Header().Get("Access-Control-Allow-Origin") != "https://allowed.example" {
		t.Fatal("allowed origin failed CORS")
	}
	tampered := *device
	tampered.Value += "a"
	responseAs[map[string]any](t, requestJSON(router, "GET", "/api/apps", "", &tampered), 401)
}

func TestBootstrapKeyRotationAndPersistedSessionSecret(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, store := testServer(t, true)
	r := server.Router()
	cookie := loginCookie(t, r, testDeviceKey)
	sameAuth, err := newAuth(store)
	if err != nil {
		t.Fatal(err)
	}
	if sameAuth.bootstrapVersion != server.auth.bootstrapVersion {
		t.Fatal("bootstrap generation changed without a key change")
	}
	server.auth = sameAuth
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", cookie), 200)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", "rotated-configured-device-key")
	restarted := NewServer(store, server.collector, server.icons, server.translate, server.staticDir, server.iconDir, nil, nil, server.knowledge.RepoStore)
	if err := restarted.InitError(); err != nil {
		t.Fatal(err)
	}
	r = restarted.Router()
	responseAs[map[string]any](t, requestJSON(r, "POST", "/api/auth/device-login", fmt.Sprintf(`{"deviceKey":%q}`, testDeviceKey), nil), 401)
	fresh := loginCookie(t, r, "rotated-configured-device-key")
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", fresh), 200)
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", cookie), 401)
}

func TestRevokedBootstrapKeyReprovisionDoesNotRestoreOldCookie(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	server, store := testServer(t, true)
	r := server.Router()
	first := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, first)
	responseAs[issuedDevice](t, exchange(r, "POST", "/api/settings/devices", `{"name":"another device"}`, nil, "", first, settings), 201)
	responseAs[map[string]any](t, exchange(r, "DELETE", "/api/settings/devices/bootstrap", "", nil, "", first, settings), 200)
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", first), 401)

	restarted := NewServer(store, server.collector, server.icons, server.translate, server.staticDir, server.iconDir, nil, nil, server.knowledge.RepoStore)
	if err := restarted.InitError(); err != nil {
		t.Fatal(err)
	}
	r = restarted.Router()
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", first), 401)
	fresh := loginCookie(t, r, testDeviceKey)
	responseAs[map[string]any](t, requestJSON(r, "GET", "/api/apps", "", fresh), 200)
	responseAs[map[string]any](t, exchange(r, "GET", "/api/settings/devices", "", nil, "", fresh, settings), 403)
}
