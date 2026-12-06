package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/db"
)

const (
	oauthCSRFCookie = "mystdio_oauth_csrf"
	consentLifetime = 10 * time.Minute
	codeLifetime    = 5 * time.Minute
)

var oauthConsentTemplate = template.Must(template.New("oauth-consent").Parse(`<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Synmensis 授权</title>
<style>
  body{font:16px/1.6 system-ui,sans-serif;background:#f6f1e7;color:#2d2925;margin:0;padding:6vh 1rem}
  main{max-width:32rem;margin:auto;background:#fffdf7;border:1px solid #dfd5c5;border-radius:14px;padding:clamp(1rem,5vw,2rem)}
  h1{font-size:1.5rem;margin:0 0 1rem}
  dl{display:grid;grid-template-columns:max-content minmax(0,1fr);gap:.5rem 1rem;padding-bottom:1rem;border-bottom:1px solid #dfd5c5}
  dt{color:#62554a}dd{margin:0;overflow-wrap:anywhere}
  label{display:block;font-weight:600}
  input[type=password]{display:block;box-sizing:border-box;width:100%;font:inherit;margin:.4rem 0 1rem;padding:.55rem .7rem;border:1px solid #9a8a78;border-radius:6px}
  button{font:inherit;padding:.55rem .85rem;border:1px solid #76523d;border-radius:6px;background:transparent;color:#442e21;cursor:pointer}
  button:first-of-type{background:#563723;color:white;margin-right:.5rem}
  [role=alert]{color:#8f301f}
</style>
<main>
{{if .Fields}}
<h1>允许访问 Synmensis 知识库？</h1>
<dl>
  <dt>应用名称</dt><dd>{{.ClientName}}</dd>
  {{if .MetadataHost}}<dt>应用来源</dt><dd>{{.MetadataHost}}</dd>{{end}}
  <dt>回调域名</dt><dd>{{.CallbackHost}}</dd>
  <dt>访问范围</dt><dd>{{.Scope}} · 按当前设置读取文档和创建笔记</dd>
  <dt>资源地址</dt><dd>{{.Resource}}</dd>
</dl>
{{if .Loopback}}<p>这个应用使用本机回调，请确认授权由此设备上的应用发起。</p>{{end}}
{{if .Problem}}<p role="alert">{{.Problem}}</p>{{end}}
<form method="post" action="/oauth/authorize">
  {{range $key, $values := .Fields}}<input type="hidden" name="{{$key}}" value="{{index $values 0}}">{{end}}
  <input type="hidden" name="csrf_token" value="{{.CSRF}}">
  <label for="password">管理员密码</label>
  <input id="password" name="password" type="password" autocomplete="current-password" required>
  <button type="submit" name="decision" value="allow">允许授权</button>
  <button type="submit" name="decision" value="deny" formnovalidate>拒绝</button>
</form>
{{else}}
<h1>无法完成授权</h1>
<p role="alert">{{.Problem}}</p>
{{end}}
</main>
</html>`))

var oauthCallbackTemplate = template.Must(template.New("oauth-callback").Parse(`<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<title>返回应用</title>
<meta http-equiv="refresh" content="0;url={{.}}">
<p><a href="{{.}}" rel="noreferrer">返回应用</a></p>
</html>`))

type oauthConsentPage struct {
	Fields                                                                 url.Values
	ClientName, CallbackHost, MetadataHost, Scope, Resource, CSRF, Problem string
	Loopback                                                               bool
}

func oauthPageHeaders(c *gin.Context) {
	c.Header("X-Frame-Options", "DENY")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	c.Header("X-Content-Type-Options", "nosniff")
	oauthNoStore(c)
}

func showOAuthPage(c *gin.Context, status int, page oauthConsentPage) {
	var response bytes.Buffer
	if err := oauthConsentTemplate.Execute(&response, page); err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	if page.Fields != nil {
		// With no-referrer, a browser may send an opaque Origin on its same-origin form POST.
		c.Header("Referrer-Policy", "same-origin")
	}
	c.Data(status, "text/html; charset=utf-8", response.Bytes())
}

func oauthPageError(c *gin.Context, status int, problem string) {
	showOAuthPage(c, status, oauthConsentPage{Problem: problem})
}

func (s *Server) oauthAuthorize(c *gin.Context) {
	base := s.publicBaseURL(c)
	post := c.Request.Method == http.MethodPost
	var params url.Values
	var err error
	if post {
		if origin := c.GetHeader("Origin"); origin != "" && origin != base && origin != s.proxy.requestOrigin(c) {
			oauthPageError(c, http.StatusForbidden, "授权请求来源无效。")
			return
		}
		params, err = oauthForm(c, false)
	} else {
		params, err = url.ParseQuery(c.Request.URL.RawQuery)
	}
	if err != nil || !uniqueOAuthParams(params) || len(c.Request.URL.RawQuery) > oauthBodyLimit {
		oauthPageError(c, http.StatusBadRequest, "invalid_request · 授权参数无效。")
		return
	}
	id, redirect := params.Get("client_id"), params.Get("redirect_uri")
	challenge := params.Get("code_challenge")
	challengeBytes, challengeErr := base64.RawURLEncoding.Strict().DecodeString(challenge)
	if params.Get("response_type") != "code" || params.Get("code_challenge_method") != "S256" ||
		challengeErr != nil || len(challenge) != 43 || len(challengeBytes) != 32 {
		oauthPageError(c, http.StatusBadRequest, "invalid_request · 授权需要 response_type=code 和 PKCE S256。")
		return
	}
	resource, ok := oauthResource(base, params.Get("resource"))
	if !ok {
		oauthPageError(c, http.StatusBadRequest, "invalid_target · 请求的资源地址无效。")
		return
	}
	if scope := params.Get("scope"); scope != "" && !slices.Contains(strings.Fields(scope), mcpScope) {
		oauthPageError(c, http.StatusBadRequest, "invalid_scope · 请求的访问范围无效。")
		return
	}
	fields := url.Values{
		"response_type": {"code"}, "client_id": {id}, "redirect_uri": {redirect},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"resource": {resource}, "scope": {mcpScope},
	}
	if params.Has("state") {
		fields.Set("state", params.Get("state"))
	}
	client, err := s.oauthClient(c.Request.Context(), id)
	if errors.Is(err, errOAuthClient) {
		oauthPageError(c, http.StatusBadRequest, "invalid_client · 应用未注册或已吊销。")
		return
	}
	if err != nil {
		oauthPageError(c, http.StatusInternalServerError, "授权服务暂不可用。")
		return
	}
	destination := oauthURL(redirect)
	if destination == nil || !slices.Contains(client.RedirectURIs, redirect) {
		oauthPageError(c, http.StatusBadRequest, "invalid_request · 回调地址与注册记录不匹配。")
		return
	}
	if post && !s.validOAuthCSRF(c, fields, params.Get("csrf_token")) {
		oauthPageError(c, http.StatusForbidden, "授权请求已过期或无效，请从应用重新发起。")
		return
	}
	page := oauthConsentPage{Fields: fields, ClientName: client.Name, CallbackHost: destination.Host,
		Scope: mcpScope, Resource: resource, Loopback: oauthLoopbackURL(redirect)}
	if page.ClientName == "" {
		page.ClientName = client.ID
	}
	if client.Source == "cimd" {
		if metadataURL, err := url.Parse(client.ID); err == nil {
			page.MetadataHost = metadataURL.Host
		}
	}
	if !post {
		nonce, err := randomKey(24)
		if err != nil || len(s.auth.secret) == 0 {
			oauthPageError(c, http.StatusInternalServerError, "授权服务暂不可用。")
			return
		}
		expires := time.Now().Add(consentLifetime)
		payload := nonce + "." + strconv.FormatInt(expires.Unix(), 10)
		page.CSRF = payload + "." + base64.RawURLEncoding.EncodeToString(s.auth.signature(oauthCSRFCookie, payload+"."+fields.Encode()))
		s.setOAuthCSRFCookie(c, page.CSRF, int(consentLifetime/time.Second), expires)
		showOAuthPage(c, http.StatusOK, page)
		return
	}
	page.CSRF = params.Get("csrf_token")
	switch params.Get("decision") {
	case "deny":
		s.finishOAuthConsent(c, destination, base, fields, "error", "access_denied")
	case "allow":
		if !s.auth.adminConfigured {
			oauthPageError(c, http.StatusForbidden, "服务器尚未配置管理员密码。")
			return
		}
		if !s.passwordMatches(params.Get("password")) {
			page.Problem = "管理员密码错误。"
			showOAuthPage(c, http.StatusForbidden, page)
			return
		}
		code, err := randomKey(32)
		now := time.Now()
		if err != nil || s.store.CreateOAuthCode(c.Request.Context(), db.OAuthCode{
			Hash: keyHash(code), ClientID: id, RedirectURI: redirect, Challenge: challenge,
			Resource: resource, Scope: mcpScope, CreatedAt: now.Unix(), ExpiresAt: now.Add(codeLifetime).Unix(),
		}) != nil {
			oauthPageError(c, http.StatusInternalServerError, "授权服务暂不可用。")
			return
		}
		s.finishOAuthConsent(c, destination, base, fields, "code", code)
	default:
		oauthPageError(c, http.StatusBadRequest, "invalid_request · 请选择允许或拒绝授权。")
	}
}

func (s *Server) setOAuthCSRFCookie(c *gin.Context, value string, maxAge int, expires time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{Name: oauthCSRFCookie, Value: value, Path: "/oauth", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.proxy.isSecureRequest(c), MaxAge: maxAge, Expires: expires})
}

func (s *Server) validOAuthCSRF(c *gin.Context, fields url.Values, supplied string) bool {
	cookie, err := c.Request.Cookie(oauthCSRFCookie)
	if err != nil || supplied == "" || len(supplied) > 128 || len(s.auth.secret) == 0 ||
		subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(supplied)) != 1 {
		return false
	}
	nonce, signed, ok := strings.Cut(supplied, ".")
	expiry, encodedSignature, complete := strings.Cut(signed, ".")
	if !ok || !complete {
		return false
	}
	expires, err := strconv.ParseInt(expiry, 10, 64)
	signature, signErr := base64.RawURLEncoding.Strict().DecodeString(encodedSignature)
	return err == nil && expires > time.Now().Unix() && signErr == nil &&
		hmac.Equal(signature, s.auth.signature(oauthCSRFCookie, nonce+"."+expiry+"."+fields.Encode()))
}

func (s *Server) finishOAuthConsent(c *gin.Context, destination *url.URL, base string, fields url.Values, key, value string) {
	query := destination.Query()
	for _, name := range []string{"code", "error", "error_description", "error_uri", "state", "iss"} {
		query.Del(name)
	}
	if fields.Has("state") {
		query.Set("state", fields.Get("state"))
	}
	query.Set("iss", base)
	query.Set(key, value)
	destination.RawQuery = query.Encode()
	destination.ForceQuery = false
	s.setOAuthCSRFCookie(c, "", -1, time.Unix(1, 0).UTC())
	callback := destination.String()
	if c.GetHeader("Sec-Fetch-Mode") == "navigate" || strings.Contains(c.GetHeader("Accept"), "text/html") {
		// Some browsers apply form-action to the entire HTTP redirect chain.
		// Commit a same-origin document before navigating to the verified callback.
		var page bytes.Buffer
		if err := oauthCallbackTemplate.Execute(&page, callback); err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", page.Bytes())
		return
	}
	c.Redirect(http.StatusFound, callback)
}
