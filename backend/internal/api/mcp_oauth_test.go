package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mystdio-deck/internal/db"
	"mystdio-deck/internal/targethttp"
)

const (
	testOAuthBase = "https://gpt.entrobane.com"
	testCallback  = "https://mcp-client.example/callback?existing=1"
	testVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	testPing      = `{"jsonrpc":"2.0","method":"ping","id":1}`
)

func newMCPTestServer(t *testing.T) (*Server, *db.Store) {
	t.Helper()
	resetAuthEnv(t)
	t.Setenv("PUBLIC_BASE_URL", testOAuthBase)
	t.Setenv("BOOTSTRAP_DEVICE_KEY", testDeviceKey)
	return testServer(t, true)
}

func testJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(data)
}

func oauthPostForm(r http.Handler, path string, params url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return exchange(r, "POST", path, params.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
	}, "", cookies...)
}

func expectStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d, body %s", w.Code, status, w.Body)
	}
}

func expectOAuthError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if got := responseAs[map[string]string](t, w, status)["error"]; got != code {
		t.Fatalf("OAuth error = %q, want %q", got, code)
	}
}

type registrationResult struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
	Method string `json:"token_endpoint_auth_method"`
}

func registerMCPClient(t *testing.T, r http.Handler, name, method string) registrationResult {
	t.Helper()
	payload := testJSON(map[string]any{
		"client_name": name, "redirect_uris": []string{testCallback, "http://localhost:18000/callback", "http://[::1]:18000/callback"},
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": method,
	})
	w := exchange(r, "POST", "/oauth/register", payload, nil, "")
	result := responseAs[registrationResult](t, w, 201)
	if result.ID == "" || w.Header().Get("Cache-Control") != "no-store" ||
		(method == "none" || method == "") != (result.Secret == "") {
		t.Fatal("incorrect dynamic registration response")
	}
	return result
}

func mcpConsentParams(clientID string) url.Values {
	return url.Values{
		"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {testCallback},
		"code_challenge": {pkceChallenge(testVerifier)}, "code_challenge_method": {"S256"},
		"resource": {testOAuthBase + "/mcp"}, "scope": {mcpScope}, "state": {"state <& test"},
	}
}

func getMCPConsent(t *testing.T, r http.Handler, params url.Values) (*httptest.ResponseRecorder, *http.Cookie) {
	t.Helper()
	w := exchange(r, "GET", testOAuthBase+"/oauth/authorize?"+params.Encode(), "", nil, "")
	expectStatus(t, w, 200)
	return w, responseCookie(t, w, oauthCSRFCookie)
}

func expectConsentRedirect(t *testing.T, w *httptest.ResponseRecorder, key string) string {
	t.Helper()
	expectStatus(t, w, 302)
	target, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	params := target.Query()
	if target.Host != "mcp-client.example" || target.Path != "/callback" || params.Get("existing") != "1" ||
		params.Get("iss") != testOAuthBase || params.Get("state") != "state <& test" || params.Get(key) == "" {
		t.Fatal("incorrect authorization callback")
	}
	return params.Get(key)
}

type tokenResult struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Type    string `json:"token_type"`
	Expires int64  `json:"expires_in"`
	Scope   string `json:"scope"`
}

func expectMCPTokens(t *testing.T, w *httptest.ResponseRecorder) tokenResult {
	t.Helper()
	tokens := responseAs[tokenResult](t, w, 200)
	for _, value := range []string{tokens.Access, tokens.Refresh} {
		decoded, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || len(decoded) != 32 {
			t.Fatal("expected a 32-byte opaque credential")
		}
	}
	if tokens.Type != "Bearer" || tokens.Expires != 3600 || tokens.Scope != mcpScope ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Pragma") != "no-cache" {
		t.Fatal("incorrect OAuth token response")
	}
	return tokens
}

func mcpRequestWithToken(r http.Handler, method, body, token string) *httptest.ResponseRecorder {
	return exchange(r, method, "/mcp", body, map[string]string{"Authorization": "Bearer " + token}, "")
}

func TestMCPDiscoveryAndDualIngressPairing(t *testing.T) {
	server, _ := newMCPTestServer(t)
	t.Setenv("GPT_API_KEY", "mcp-test-static-secret")
	r := server.Router()
	headers := map[string]string{"X-Forwarded-Proto": "https", "Origin": "https://deck.entrobane.com:8443"}
	const deck = "http://deck.entrobane.com:8443"
	const proxy = "127.0.0.1:1234"
	for _, endpoint := range []string{"/.well-known/oauth-protected-resource", mcpResourceMetadata,
		"/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"} {
		w := exchange(r, "GET", deck+endpoint, "", headers, proxy)
		result := responseAs[map[string]any](t, w, 200)
		if w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("discovery CORS missing on %s", endpoint)
		}
		if strings.Contains(endpoint, "protected-resource") {
			if result["resource"] != testOAuthBase+"/mcp" || fmt.Sprint(result["authorization_servers"]) != "["+testOAuthBase+"]" ||
				fmt.Sprint(result["scopes_supported"]) != "[mcp:tools]" || fmt.Sprint(result["bearer_methods_supported"]) != "[header]" {
				t.Fatalf("incorrect resource metadata: %v", result)
			}
		} else {
			for key, value := range map[string]string{
				"issuer": testOAuthBase, "authorization_endpoint": testOAuthBase + "/oauth/authorize",
				"token_endpoint": testOAuthBase + "/oauth/token", "registration_endpoint": testOAuthBase + "/oauth/register",
				"revocation_endpoint": testOAuthBase + "/oauth/revoke",
			} {
				if result[key] != value {
					t.Errorf("%s %s = %v, want %s", endpoint, key, result[key], value)
				}
			}
			if result["client_id_metadata_document_supported"] != true || fmt.Sprint(result["code_challenge_methods_supported"]) != "[S256]" {
				t.Fatalf("incorrect authorization metadata: %v", result)
			}
		}
		for _, secret := range []string{"mcp-test-static-secret", "test-admin-secret", testDeviceKey, "session_secret"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatal("public discovery disclosed credentials")
			}
		}
	}
	for _, endpoint := range []string{"/mcp", "/oauth/register", "/oauth/token", "/oauth/revoke",
		"/.well-known/oauth-protected-resource", mcpResourceMetadata, "/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"} {
		w := exchange(r, "OPTIONS", endpoint, "", map[string]string{
			"Origin": "https://mcp-client.example", "Access-Control-Request-Headers": "Authorization, MCP-Protocol-Version",
		}, "")
		expectStatus(t, w, 204)
		if w.Header().Get("Access-Control-Allow-Origin") != "*" ||
			w.Header().Get("Access-Control-Allow-Methods") != "GET, POST, DELETE, OPTIONS" ||
			!strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), "Mcp-Session-Id") ||
			!strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), "WWW-Authenticate") {
			t.Fatalf("incomplete preflight on %s", endpoint)
		}
	}
	device := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, device)
	issued := responseAs[issuedDevice](t, exchange(r, "POST", deck+"/api/settings/devices",
		`{"name":"Phone"}`, headers, proxy, device, settings), 201)
	if issued.PairingURL != "https://deck.entrobane.com:8443/?pair="+url.QueryEscape(issued.PairingToken) {
		t.Fatalf("pairing origin = %q", strings.Split(issued.PairingURL, "?")[0])
	}
	schema := responseAs[struct{ Servers []struct{ URL string } }](t,
		exchange(r, "GET", deck+"/api/gpt/openapi.json", "", headers, proxy), 200)
	if len(schema.Servers) != 1 || schema.Servers[0].URL != testOAuthBase {
		t.Fatalf("incorrect OpenAPI origin: %v", schema.Servers)
	}
}

func TestMCPOAuthPKCEFlow(t *testing.T) {
	server, store := newMCPTestServer(t)
	r := server.Router()
	device := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, device)
	for _, cookies := range [][]*http.Cookie{nil, {device, settings}} {
		w := exchange(r, "POST", "/mcp", testPing, nil, "", cookies...)
		expectStatus(t, w, 401)
		if w.Header().Get("WWW-Authenticate") != `Bearer resource_metadata="`+testOAuthBase+mcpResourceMetadata+`", scope="mcp:tools"` {
			t.Fatalf("incorrect MCP challenge: %q", w.Header().Get("WWW-Authenticate"))
		}
	}
	for _, redirect := range []string{"javascript:alert(1)", "https://*.example/cb", "https://client.example/cb#",
		"http://client.example/cb", "https://user@client.example/cb", "https://192.168.0.10/cb"} {
		w := exchange(r, "POST", "/oauth/register", testJSON(map[string]any{"redirect_uris": []string{redirect}}), nil, "")
		expectOAuthError(t, w, 400, "invalid_redirect_uri")
	}
	client := registerMCPClient(t, r, "<script>OAuth Client</script>", "")
	params := mcpConsentParams(client.ID)
	for _, invalid := range []struct{ key, value string }{
		{"redirect_uri", "https://other.example/callback"}, {"code_challenge", ""}, {"code_challenge_method", "plain"},
		{"resource", "https://other.example/mcp"}, {"scope", "password:read"},
	} {
		bad := mcpConsentParams(client.ID)
		bad.Set(invalid.key, invalid.value)
		w := exchange(r, "GET", "/oauth/authorize?"+bad.Encode(), "", nil, "")
		expectStatus(t, w, 400)
		if w.Header().Get("Location") != "" {
			t.Fatal("invalid consent unexpectedly redirected")
		}
	}
	w, csrf := getMCPConsent(t, r, params)
	page := w.Body.String()
	if !csrf.HttpOnly || !csrf.Secure || csrf.Path != "/oauth" || csrf.SameSite != http.SameSiteLaxMode || w.Header().Get("Referrer-Policy") != "same-origin" ||
		w.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self'") ||
		!strings.Contains(page, `name="csrf_token" value="`+csrf.Value+`"`) || !strings.Contains(page, "mcp-client.example") ||
		!strings.Contains(page, "&lt;script&gt;OAuth Client&lt;/script&gt;") || strings.Contains(page, "<script>") {
		t.Fatal("consent page is missing security headers, escaping, or CSRF protection")
	}
	params.Set("csrf_token", csrf.Value)
	params.Set("decision", "allow")
	params.Set("password", "test-admin-secret")
	expectStatus(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params), 403)
	params.Set("state", "tampered")
	expectStatus(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf), 403)
	params.Set("state", "state <& test")
	params.Set("password", "wrong-password")
	expectStatus(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf), 403)
	params.Set("password", "test-admin-secret")
	code := expectConsentRedirect(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf), "code")
	var storedCode string
	var codeTTL int64
	if err := store.DB.QueryRow("SELECT code_hash, expires_at-created_at FROM oauth_codes").Scan(&storedCode, &codeTTL); err != nil ||
		storedCode != keyHash(code) || codeTTL != 300 {
		t.Fatal("authorization code was not stored as a five-minute digest")
	}
	tokenParams := url.Values{
		"client_id": {client.ID}, "grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {testCallback},
		"code_verifier": {strings.Repeat("x", 43)}, "resource": {testOAuthBase + "/"},
	}
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", tokenParams), 400, "invalid_grant")
	tokenParams.Set("code_verifier", testVerifier)
	tokenParams.Set("resource", "https://wrong.example/mcp")
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", tokenParams), 400, "invalid_target")
	tokenParams.Set("resource", testOAuthBase+"/")
	tokens := expectMCPTokens(t, oneOAuthWinner(t, func() *httptest.ResponseRecorder {
		return oauthPostForm(r, "/oauth/token", tokenParams)
	}))
	var accessHash, refreshHash string
	var refreshTTL int64
	if err := store.DB.QueryRow("SELECT access_hash, refresh_hash, refresh_expires_at-created_at FROM oauth_tokens").
		Scan(&accessHash, &refreshHash, &refreshTTL); err != nil || accessHash != keyHash(tokens.Access) ||
		refreshHash != keyHash(tokens.Refresh) || refreshTTL != 30*86400 {
		t.Fatal("token pair was not stored as digests with the required lifetime")
	}
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", tokenParams), 400, "invalid_grant")
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tokens.Refresh), 401)
	t.Setenv("GPT_API_KEY", "static-gpt-credential")
	expectStatus(t, exchange(r, "GET", "/api/gpt/index", "", map[string]string{"Authorization": "Bearer " + tokens.Access}, ""), 401)

	testMCPTools(t, r, server, tokens.Access, device, settings)
	listPath := "/api/settings/oauth-tokens"
	expectStatus(t, exchange(r, "GET", listPath, "", nil, ""), 401)
	expectStatus(t, exchange(r, "GET", listPath, "", nil, "", device), 403)
	expectStatus(t, mcpRequestWithToken(r, "GET", "", tokens.Access), 405)
	expectStatus(t, mcpRequestWithToken(r, "DELETE", "", tokens.Access), 204)
	w = exchange(r, "GET", listPath, "", nil, "", device, settings)
	issued := responseAs[struct{ Items []db.OAuthToken }](t, w, 200)
	if len(issued.Items) != 1 || issued.Items[0].LastUsedAt <= 0 || issued.Items[0].ClientName != "<script>OAuth Client</script>" ||
		issued.Items[0].Resource != testOAuthBase+"/mcp" || strings.Contains(w.Body.String(), accessHash) || strings.Contains(w.Body.String(), refreshHash) {
		t.Fatal("incorrect settings authorization list")
	}
	issuedID := issued.Items[0].ID
	refresh := testJSON(map[string]string{"client_id": client.ID, "grant_type": "refresh_token", "refresh_token": tokens.Refresh})
	next := expectMCPTokens(t, oneOAuthWinner(t, func() *httptest.ResponseRecorder {
		return exchange(r, "POST", "/oauth/token", refresh, nil, "")
	}))
	if next.Access == tokens.Access || next.Refresh == tokens.Refresh {
		t.Fatal("refresh did not rotate both credentials")
	}
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tokens.Access), 401)
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, next.Access), 200)
	expectOAuthError(t, exchange(r, "POST", "/oauth/token", refresh, nil, ""), 400, "invalid_grant")
	expectStatus(t, exchange(r, "DELETE", listPath+"/"+issuedID, "", nil, "", device), 403)
	expectStatus(t, exchange(r, "DELETE", listPath+"/"+issuedID, "", nil, "", device, settings), 200)
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, next.Access), 401)
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", url.Values{
		"client_id": {client.ID}, "grant_type": {"refresh_token"}, "refresh_token": {next.Refresh},
	}), 400, "invalid_grant")
}

func oneOAuthWinner(t *testing.T, call func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-start
			results <- call()
		}()
	}
	close(start)
	first, second := <-results, <-results
	if second.Code == 200 {
		first, second = second, first
	}
	expectStatus(t, first, 200)
	expectOAuthError(t, second, 400, "invalid_grant")
	return first
}

func testMCPTools(t *testing.T, r http.Handler, server *Server, token string, device, settings *http.Cookie) {
	t.Helper()
	for path, body := range map[string]string{
		"wiki/sample.md":  "# MCP search fixture\n中文📚资料",
		"wiki/archive.md": "---\nstatus: archived\n---\n# MCP search fixture",
	} {
		responseAs[map[string]any](t, requestJSON(r, "POST", "/api/synmensis/doc?path="+url.QueryEscape(path),
			testJSON(map[string]string{"content": body}), device), 201)
	}
	overview := filepath.Join(filepath.Dir(server.iconDir), "synmensis", "wiki", "_index.md")
	if err := os.WriteFile(overview, []byte("# Wiki overview"), 0o600); err != nil {
		t.Fatal(err)
	}
	post := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := mcpRequestWithToken(r, "POST", body, token)
		expectStatus(t, w, status)
		return w
	}
	initialize := post(`{"jsonrpc":"2.0","method":"initialize","id":"init","params":{"protocolVersion":"2025-11-25"}}`, 200)
	init := responseAs[struct {
		ID     string
		Result struct {
			ProtocolVersion string
			Capabilities    struct{ Tools struct{ ListChanged bool } }
			ServerInfo      struct{ Name, Version string }
			Instructions    string
		}
	}](t, initialize, 200)
	if init.ID != "init" || init.Result.ProtocolVersion != "2025-11-25" || initialize.Header().Get(mcpVersionHeader) != "2025-11-25" ||
		init.Result.ServerInfo.Name != "synmensis-mcp" || init.Result.ServerInfo.Version != "1.0.0" ||
		init.Result.Capabilities.Tools.ListChanged || !strings.Contains(init.Result.Instructions, "synmensis_read_doc") {
		t.Fatal("incorrect MCP initialization")
	}
	if w := post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202); w.Body.Len() != 0 {
		t.Fatal("MCP notification returned a payload")
	}
	list := responseAs[struct {
		Result struct {
			Tools []struct {
				Name        string
				InputSchema map[string]any
				Annotations map[string]bool
			}
		}
	}](t, post(`{"jsonrpc":"2.0","method":"tools/list","id":2}`, 200), 200)
	wantNames := []string{"synmensis_index", "synmensis_search", "synmensis_read_doc", "synmensis_create_note"}
	if len(list.Result.Tools) != len(wantNames) {
		t.Fatalf("tools/list has %d tools", len(list.Result.Tools))
	}
	for i, tool := range list.Result.Tools {
		readOnly := i < 3
		if tool.Name != wantNames[i] || tool.InputSchema["type"] != "object" || tool.InputSchema["properties"] == nil ||
			len(tool.Annotations) != 4 || tool.Annotations["readOnlyHint"] != readOnly || tool.Annotations["idempotentHint"] != readOnly ||
			tool.Annotations["destructiveHint"] || tool.Annotations["openWorldHint"] {
			t.Fatalf("tool definition = %+v", tool)
		}
	}
	toolCall := func(name, args string, wantError bool) map[string]any {
		t.Helper()
		body := fmt.Sprintf(`{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":%q,"arguments":%s}}`, name, args)
		result := responseAs[struct {
			Result struct {
				Content           []struct{ Type, Text string }
				StructuredContent map[string]any
				IsError           *bool
			}
		}](t, post(body, 200), 200).Result
		if result.IsError == nil || *result.IsError != wantError || len(result.Content) != 1 || result.Content[0].Type != "text" {
			t.Fatalf("incorrect result for %s: %+v", name, result)
		}
		if !wantError && result.Content[0].Text != testJSON(result.StructuredContent) {
			// Struct-backed results may serialize keys in a different order.
			var textJSON any
			if err := json.Unmarshal([]byte(result.Content[0].Text), &textJSON); err != nil || testJSON(textJSON) != testJSON(result.StructuredContent) {
				t.Fatalf("text and structured results differ for %s", name)
			}
		}
		return result.StructuredContent
	}
	index := toolCall("synmensis_index", `{"dir":"wiki"}`, false)
	if index["indexPath"] != "wiki/_index.md" || index["indexContent"] != "# Wiki overview" || index["indexTruncated"] != false ||
		!strings.Contains(fmt.Sprint(index["items"]), "wiki/sample.md") {
		t.Fatalf("incorrect MCP directory listing: %v", index)
	}
	search := toolCall("synmensis_search", `{"q":"MCP search fixture","dir":"wiki","limit":4}`, false)
	if items := search["items"].([]any); len(items) != 1 || !strings.Contains(fmt.Sprint(items), "wiki/sample.md") {
		t.Fatalf("incorrect MCP search: %v", search)
	}
	first := toolCall("synmensis_read_doc", `{"path":"wiki/sample.md","maxChars":23}`, false)
	if first["truncated"] != true || first["nextOffset"] != float64(23) {
		t.Fatalf("incorrect MCP page marker: %v", first)
	}
	next := toolCall("synmensis_read_doc", `{"path":"wiki/sample.md","offset":23}`, false)
	if next["truncated"] != false || next["sha"] != first["sha"] ||
		first["content"].(string)+next["content"].(string) != "# MCP search fixture\n中文📚资料" {
		t.Fatal("MCP pagination failed to round-trip Unicode text")
	}
	toolCall("synmensis_read_doc", `{"path":"../outside.md"}`, true)
	toolCall("synmensis_read_doc", `{"path":"wiki/missing.md"}`, true)
	toolCall("synmensis_create_note", `{"target":"afflatus","content":"blocked"}`, true)
	inbox := toolCall("synmensis_create_note", `{"title":"MCP Inbox","content":"capture", "tags":["test"]}`, false)
	if !strings.HasPrefix(inbox["path"].(string), "inbox/") {
		t.Fatalf("MCP note used the wrong default target: %v", inbox)
	}
	expectStatus(t, exchange(r, "PUT", "/api/settings/policy", `{"gptWriteDirs":["inbox","afflatus"]}`, nil, "", device, settings), 200)
	afflatus := toolCall("synmensis_create_note", `{"target":"afflatus","title":"MCP Thought","content":"permitted"}`, false)
	if !strings.HasPrefix(afflatus["path"].(string), "afflatus/") {
		t.Fatalf("MCP note missed the live afflatus permission: %v", afflatus)
	}
}

func TestMCPStaticBearerAndTransport(t *testing.T) {
	server, _ := newMCPTestServer(t)
	const key = "mcp-test-static-secret"
	t.Setenv("GPT_API_KEY", key)
	r := server.Router()
	for _, version := range append(append([]string{}, mcpVersions...), "2099-01-01") {
		w := mcpRequestWithToken(r, "POST", fmt.Sprintf(`{"jsonrpc":"2.0","method":"initialize","id":9,"params":{"protocolVersion":%q}}`, version), key)
		out := responseAs[struct {
			Result struct{ ProtocolVersion string }
		}](t, w, 200)
		want := version
		if version == "2099-01-01" {
			want = "2025-06-18"
		}
		if w.Header().Get(mcpVersionHeader) != want || out.Result.ProtocolVersion != want {
			t.Fatalf("version %s negotiated as %s", version, out.Result.ProtocolVersion)
		}
	}
	for _, tc := range []struct {
		body         string
		status, code int
	}{
		{`{"jsonrpc":"2.0","method":"nonexistent","id":2}`, 200, -32601},
		{`{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"nonexistent"}}`, 200, -32602},
		{`{"jsonrpc":"2.0","method":"ping","id":null}`, 400, -32600},
		{`{"jsonrpc":"2.0","method":`, 400, -32700},
		{strings.Repeat(" ", mcpBodyLimit+1), 413, -32600},
	} {
		w := mcpRequestWithToken(r, "POST", tc.body, key)
		result := responseAs[struct{ Error struct{ Code int } }](t, w, tc.status)
		if result.Error.Code != tc.code {
			t.Fatalf("RPC code = %d, want %d", result.Error.Code, tc.code)
		}
	}
	get := mcpRequestWithToken(r, "GET", "", key)
	expectStatus(t, get, 405)
	if get.Header().Get("Allow") != "POST, OPTIONS" {
		t.Fatal("MCP GET did not advertise the stateless transport")
	}
	headers := map[string]string{"Authorization": "Bearer " + key, mcpVersionHeader: "2025-11-25", "Origin": "https://client.example"}
	w := exchange(r, "POST", testOAuthBase+"/mcp", testPing, headers, "")
	expectStatus(t, w, 200)
	if w.Header().Get(mcpVersionHeader) != "2025-11-25" {
		t.Fatal("stateless request did not echo its negotiated version")
	}
	headers[mcpVersionHeader] = "invalid"
	expectStatus(t, exchange(r, "POST", testOAuthBase+"/mcp", testPing, headers, ""), 400)
	delete(headers, mcpVersionHeader)
	headers["Origin"] = "null"
	expectStatus(t, exchange(r, "POST", testOAuthBase+"/mcp", testPing, headers, ""), 403)
	device := loginCookie(t, r, testDeviceKey)
	settings := unlockCookie(t, r, device)
	expectStatus(t, exchange(r, "PUT", "/api/settings/policy", `{"gptEnabled":false}`, nil, "", device, settings), 200)
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, key), 403)
}

func TestOAuthConfidentialClientsAndRevocationEndpoint(t *testing.T) {
	server, store := newMCPTestServer(t)
	r := server.Router()
	for _, method := range []string{"client_secret_post", "client_secret_basic"} {
		t.Run(method, func(t *testing.T) {
			client := registerMCPClient(t, r, method, method)
			record, err := store.OAuthClientByID(context.Background(), client.ID)
			if err != nil || record.SecretHash != keyHash(client.Secret) || client.Method != method {
				t.Fatal("incorrect confidential registration")
			}
			params := mcpConsentParams(client.ID)
			_, csrf := getMCPConsent(t, r, params)
			params.Set("csrf_token", csrf.Value)
			params.Set("decision", "allow")
			params.Set("password", "test-admin-secret")
			code := expectConsentRedirect(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf), "code")
			body := map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": testCallback,
				"code_verifier": testVerifier, "client_id": client.ID}
			expectOAuthError(t, exchange(r, "POST", "/oauth/token", testJSON(body), nil, ""), 400, "invalid_client")
			var headers map[string]string
			if method == "client_secret_basic" {
				delete(body, "client_id")
				headers = map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(client.ID+":"+client.Secret))}
			} else {
				body["client_secret"] = client.Secret
			}
			tokens := expectMCPTokens(t, exchange(r, "POST", "/oauth/token", testJSON(body), headers, ""))
			expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tokens.Access), 200)
			expectStatus(t, oauthPostForm(r, "/oauth/revoke", url.Values{"token": {tokens.Access}}), 200)
			expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tokens.Access), 200)
			revoke := map[string]string{"token": tokens.Refresh, "token_type_hint": "refresh_token"}
			if method == "client_secret_post" {
				revoke["client_id"], revoke["client_secret"] = client.ID, client.Secret
			}
			expectStatus(t, exchange(r, "POST", "/oauth/revoke", testJSON(revoke), headers, ""), 200)
			expectStatus(t, exchange(r, "POST", "/oauth/revoke", testJSON(revoke), headers, ""), 200)
			expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tokens.Access), 401)
		})
	}
	client := registerMCPClient(t, r, "Public client", "none")
	params := mcpConsentParams(client.ID)
	_, csrf := getMCPConsent(t, r, params)
	params.Set("csrf_token", csrf.Value)
	params.Set("decision", "deny")
	if denied := expectConsentRedirect(t, oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf), "error"); denied != "access_denied" {
		t.Fatalf("denied consent = %q", denied)
	}
}

type oauthTestTransport func(*http.Request) (*http.Response, error)

func (transport oauthTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestOAuthCIMDDiscoveryAndNetworkBoundaries(t *testing.T) {
	server, store := newMCPTestServer(t)
	const clientID = "https://mcp-client.example/oauth/client.json"
	r := server.Router()
	// Exercise the real public transport with the legacy private-target flag enabled.
	for _, target := range []string{"https://127.0.0.1/", "https://localhost/", "https://[::ffff:127.0.0.1]/", "https://100.64.0.1/"} {
		resp, err := newOAuthMetadataHTTP().Get(target)
		if resp != nil {
			resp.Body.Close()
		}
		if !errors.Is(err, targethttp.ErrBlockedTarget) {
			t.Fatalf("public client did not reject %s: %v", target, err)
		}
	}
	var fetches int
	server.oauthMetadataHTTP.Transport = oauthTestTransport(func(req *http.Request) (*http.Response, error) {
		fetches++
		docID := req.URL.String()
		status, headers := 200, make(http.Header)
		body := testJSON(map[string]any{"client_id": docID, "client_name": "Metadata client", "redirect_uris": []string{testCallback}})
		switch req.URL.Path {
		case "/wrong-id":
			body = strings.Replace(body, docID, clientID, 1)
		case "/large":
			body += strings.Repeat(" ", oauthBodyLimit)
		case "/redirect":
			status = http.StatusFound
			headers.Set("Location", "https://mcp-client.example/oauth/client.json")
		case "/oauth/client.json", "/oauth/token-client.json":
			if req.Method != http.MethodGet || req.Header.Get("Accept") != "application/json" {
				t.Fatal("incorrect CIMD request")
			}
		default:
			t.Fatalf("unexpected fetch: %s", req.URL)
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for range 2 {
		w, _ := getMCPConsent(t, r, mcpConsentParams(clientID))
		if !strings.Contains(w.Body.String(), "Metadata client") {
			t.Fatal("CIMD name missing on consent page")
		}
	}
	record, err := store.OAuthClientByID(context.Background(), clientID)
	if err != nil || record.Source != "cimd" || fetches != 1 {
		t.Fatalf("CIMD was not cached: fetches=%d, error=%v", fetches, err)
	}
	for _, target := range []string{"https://127.0.0.1/client", "https://mcp-client.example/wrong-id", "https://mcp-client.example/large",
		"https://mcp-client.example/redirect"} {
		w := exchange(r, "GET", "/oauth/authorize?"+mcpConsentParams(target).Encode(), "", nil, "")
		expectStatus(t, w, 400)
		if w.Header().Get("Location") != "" || !strings.Contains(w.Body.String(), "invalid_client") {
			t.Fatal("failed CIMD should stay on the error page")
		}
	}
	if fetches != 4 {
		t.Fatalf("unexpected number of fetches: %d", fetches)
	}
	const tokenClientID = "https://mcp-client.example/oauth/token-client.json"
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", url.Values{
		"client_id": {tokenClientID}, "grant_type": {"refresh_token"}, "refresh_token": {"unissued"},
	}), 400, "invalid_grant")
	if _, err := store.OAuthClientByID(context.Background(), tokenClientID); err != nil || fetches != 5 {
		t.Fatal("token endpoint failed to register a new CIMD client")
	}
}

func TestOAuthTokenAudienceExpiryAndClientRevocation(t *testing.T) {
	server, store := newMCPTestServer(t)
	r := server.Router()
	registered := registerMCPClient(t, r, "Expiry test", "none")
	now := time.Now().Unix()
	ctx := context.Background()
	for _, tc := range []struct {
		id, resource string
		expires      int64
		want         int
	}{
		{"wrong-aud", "https://other.example/mcp", now + 3600, 401},
		{"expired", testOAuthBase + "/mcp", now - 1, 401},
		{"live", testOAuthBase, now + 3600, 200},
	} {
		err := store.CreateOAuthToken(ctx, db.OAuthToken{
			ID: tc.id, ClientID: registered.ID, AccessHash: keyHash(tc.id), RefreshHash: keyHash(tc.id + "-refresh"),
			Resource: tc.resource, Scope: mcpScope, AccessExpiresAt: tc.expires, RefreshExpiresAt: now - 1, CreatedAt: now - 3600,
		})
		if err != nil {
			t.Fatal(err)
		}
		expectStatus(t, mcpRequestWithToken(r, "POST", testPing, tc.id), tc.want)
	}
	if _, err := store.DB.Exec("UPDATE oauth_tokens SET last_used_at=? WHERE id=?", now-30, "live"); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, "live"), 200)
	touched, err := store.OAuthTokenByAccessHash(ctx, keyHash("live"), now)
	if err != nil || touched.LastUsedAt != now-30 {
		t.Fatal("token usage update was not throttled")
	}
	expectStatus(t, oauthPostForm(r, "/oauth/revoke", url.Values{"token": {"live"}}), 200)
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, "live"), 401)
	if err := store.CreateOAuthToken(ctx, db.OAuthToken{
		ID: "revoked-client", ClientID: registered.ID, AccessHash: keyHash("revoked-client"), RefreshHash: keyHash("revoked-client-refresh"),
		Resource: testOAuthBase + "/mcp", Scope: mcpScope, AccessExpiresAt: now + 3600, RefreshExpiresAt: now + 3600, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE oauth_clients SET revoked_at=? WHERE client_id=?", now, registered.ID); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, mcpRequestWithToken(r, "POST", testPing, "revoked-client"), 401)
	expectOAuthError(t, oauthPostForm(r, "/oauth/token", url.Values{
		"client_id": {registered.ID}, "grant_type": {"refresh_token"}, "refresh_token": {"revoked-client-refresh"},
	}), 400, "invalid_client")
}

func TestOAuthRegistrationCleanupAndLimits(t *testing.T) {
	server, store := newMCPTestServer(t)
	r := server.Router()
	now := time.Now().Unix()
	if _, err := store.DB.Exec(`
		WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id + 1 FROM n WHERE id < 200)
		INSERT INTO oauth_clients (client_id, redirect_uris, created_at)
		SELECT 'registered-' || id, '[]', CASE WHEN id <= 2 THEN ? ELSE ? END FROM n
	`, now-25*3600, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`
		INSERT INTO oauth_codes (code_hash, client_id, redirect_uri, code_challenge, resource, scope, expires_at, created_at)
		VALUES ('expired-code', 'registered-1', ?, '', ?, ?, ?, ?)
	`, testCallback, testOAuthBase+"/mcp", mcpScope, now-1, now-301); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.CreateOAuthToken(ctx, db.OAuthToken{
		ID: "previous-grant", ClientID: "registered-2", AccessHash: keyHash("previous-access"), RefreshHash: keyHash("previous-refresh"),
		Resource: testOAuthBase + "/mcp", Scope: mcpScope, AccessExpiresAt: now - 1, RefreshExpiresAt: now + 3600, CreatedAt: now - 3601,
	}); err != nil {
		t.Fatal(err)
	}
	registerMCPClient(t, r, "Replacement", "none")
	if _, err := store.OAuthClientByID(ctx, "registered-1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("abandoned DCR client not cleaned: %v", err)
	}
	if _, err := store.OAuthClientByID(ctx, "registered-2"); err != nil {
		t.Fatalf("previously authorized DCR client was removed: %v", err)
	}
	body := testJSON(map[string]any{"redirect_uris": []string{testCallback}})
	expectOAuthError(t, exchange(r, "POST", "/oauth/register", body, nil, ""), 429, "registration_limit_exceeded")
	for range 8 {
		expectOAuthError(t, exchange(r, "POST", "/oauth/register", `{}`, nil, ""), 400, "invalid_redirect_uri")
	}
	w := exchange(r, "POST", "/oauth/register", `{}`, nil, "")
	expectStatus(t, w, 429)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("DCR IP limit is missing its retry interval")
	}
}

func TestOAuthConsentWithoutAdminPassword(t *testing.T) {
	resetAuthEnv(t)
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("PUBLIC_BASE_URL", testOAuthBase)
	server, _ := testServer(t, true)
	r := server.Router()
	client := registerMCPClient(t, r, "No password", "none")
	params := mcpConsentParams(client.ID)
	_, csrf := getMCPConsent(t, r, params)
	params.Set("csrf_token", csrf.Value)
	params.Set("decision", "allow")
	params.Set("password", "")
	w := oauthPostForm(r, testOAuthBase+"/oauth/authorize", params, csrf)
	expectStatus(t, w, 403)
	if w.Header().Get("Location") != "" {
		t.Fatal("unconfigured administrator password allowed consent")
	}
}

func TestOAuthBrowserConsentCallback(t *testing.T) {
	server, _ := newMCPTestServer(t)
	r := server.Router()
	client := registerMCPClient(t, r, "Browser client", "none")
	params := mcpConsentParams(client.ID)
	_, csrf := getMCPConsent(t, r, params)
	params.Set("csrf_token", csrf.Value)
	params.Set("decision", "allow")
	params.Set("password", "test-admin-secret")
	w := exchange(r, "POST", testOAuthBase+"/oauth/authorize", params.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded", "Sec-Fetch-Mode": "navigate", "Origin": testOAuthBase,
	}, "", csrf)
	expectStatus(t, w, 200)
	page := w.Body.String()
	const refresh = `http-equiv="refresh" content="0;url=`
	_, target, found := strings.Cut(page, refresh)
	rawURL, _, _ := strings.Cut(target, `"`)
	callback, err := url.Parse(html.UnescapeString(rawURL))
	if !found || err != nil || callback.Host != "mcp-client.example" || callback.Path != "/callback" ||
		callback.Query().Get("iss") != testOAuthBase || callback.Query().Get("state") != "state <& test" ||
		w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Location") != "" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self'") || strings.Contains(page, "test-admin-secret") {
		t.Fatal("invalid same-origin consent completion page")
	}
	expectMCPTokens(t, oauthPostForm(r, "/oauth/token", url.Values{
		"client_id": {client.ID}, "grant_type": {"authorization_code"}, "redirect_uri": {testCallback},
		"code": {callback.Query().Get("code")}, "code_verifier": {testVerifier},
	}))
}
