package api

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	rateLimitWindow = time.Minute
	maxRateLimitIPs = 4096
)

type ipWindow struct {
	count   int
	expires time.Time
}

type ipLimiter struct {
	mu          sync.Mutex
	windows     map[string]ipWindow
	nextCleanup time.Time
	limit       int
}

func rateLimit(limit int) gin.HandlerFunc {
	limiter := ipLimiter{limit: limit, windows: make(map[string]ipWindow)}
	return func(c *gin.Context) {
		allowed, retryIn := limiter.allow(c.ClientIP(), time.Now())
		if !allowed {
			seconds := (retryIn + time.Second - 1) / time.Second
			c.Header("Retry-After", strconv.Itoa(int(seconds)))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "请求过于频繁，请稍后重试"})
			return
		}
		c.Next()
	}
}

func (l *ipLimiter) allow(ip string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.nextCleanup) {
		for key, window := range l.windows {
			if !now.Before(window.expires) {
				delete(l.windows, key)
			}
		}
		l.nextCleanup = now.Add(rateLimitWindow)
	}
	window, exists := l.windows[ip]
	if !exists && len(l.windows) >= maxRateLimitIPs {
		return false, l.nextCleanup.Sub(now)
	}
	if !now.Before(window.expires) {
		window = ipWindow{expires: now.Add(rateLimitWindow)}
	}
	if window.count >= l.limit {
		return false, window.expires.Sub(now)
	}
	window.count++
	l.windows[ip] = window
	return true, 0
}
