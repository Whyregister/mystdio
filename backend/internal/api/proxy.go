package api

import (
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/synmensis"
)

const defaultProxies = "127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"

type proxyTrust struct{ networks []*net.IPNet }

func (p *proxyTrust) configure(r *gin.Engine) error {
	p.networks = nil
	value, set := os.LookupEnv("TRUSTED_PROXIES")
	if !set {
		value = defaultProxies
	}
	var proxies []string
	if value = strings.TrimSpace(value); value != "" && !strings.EqualFold(value, "none") {
		for _, item := range strings.Split(value, ",") {
			item = strings.TrimSpace(item)
			if ip := net.ParseIP(item); ip != nil {
				if ip.To4() != nil {
					item += "/32"
				} else {
					item += "/128"
				}
			}
			_, subnet, err := net.ParseCIDR(item)
			if err != nil {
				return err
			}
			proxies = append(proxies, item)
			p.networks = append(p.networks, subnet)
		}
	}
	r.RemoteIPHeaders = []string{"X-Forwarded-For"}
	return r.SetTrustedProxies(proxies)
}

func (p proxyTrust) isSecureRequest(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		host = c.Request.RemoteAddr
	}
	ip := net.ParseIP(host)
	for _, network := range p.networks {
		if network.Contains(ip) {
			return strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https")
		}
	}
	return false
}

func (p proxyTrust) requestOrigin(c *gin.Context) string {
	scheme := "http"
	if p.isSecureRequest(c) {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

func (p proxyTrust) resolvePublicBaseURL(c *gin.Context, configuredURL string) string {
	environment := strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")), "/")
	if synmensis.ValidPublicURL(environment) {
		return environment
	}
	if synmensis.ValidPublicURL(configuredURL) {
		return configuredURL
	}
	return p.requestOrigin(c)
}

func (p proxyTrust) corsMiddleware() gin.HandlerFunc {
	allowed := map[string]bool{}
	for _, raw := range strings.Split(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		origin := strings.TrimSpace(raw)
		if synmensis.ValidPublicURL(origin) {
			allowed[origin] = true
		}
	}
	return func(c *gin.Context) {
		name, method := c.Request.URL.Path, c.Request.Method
		c.Header("Referrer-Policy", "no-referrer")
		if !strings.HasPrefix(name, "/api/") {
			c.Next()
			return
		}
		c.Header("Cache-Control", "no-store")
		if strings.HasPrefix(name, "/api/gpt/") {
			c.Next()
			return
		}
		c.Header("Vary", "Origin")
		origin := c.GetHeader("Origin")
		if origin != "" && (allowed[origin] || origin == p.requestOrigin(c)) {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
			c.Header("Access-Control-Expose-Headers", "ETag")
		} else if origin != "" && method != http.MethodGet && method != http.MethodHead {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "请求来源未获授权"})
			return
		}
		if method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
