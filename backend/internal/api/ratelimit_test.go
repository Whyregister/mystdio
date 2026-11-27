package api

import (
	"testing"
	"time"
)

func TestRateLimiterExpiresAndCleansUpWindows(t *testing.T) {
	l := ipLimiter{limit: 1, windows: make(map[string]ipWindow)}
	now := time.Now()
	if ok, _ := l.allow("192.0.2.10", now); !ok {
		t.Fatal("first request was blocked")
	}
	if ok, retry := l.allow("192.0.2.10", now.Add(time.Second)); ok || retry != 59*time.Second {
		t.Fatalf("second request allowed = %v, retry in %v", ok, retry)
	}
	if ok, _ := l.allow("192.0.2.11", now.Add(time.Minute)); !ok || len(l.windows) != 1 {
		t.Fatalf("rate limiter retained expired IPs: %+v", l.windows)
	}
	if ok, _ := l.allow("192.0.2.10", now.Add(time.Minute)); !ok {
		t.Fatal("expired IP could not make a request again")
	}
}
