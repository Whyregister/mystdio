package monitor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckServicesBoundsConcurrentRequests(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	var active, peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := active.Add(1)
		defer active.Add(-1)
		for previous := peak.Load(); count > previous && !peak.CompareAndSwap(previous, count); previous = peak.Load() {
		}
		time.Sleep(40 * time.Millisecond)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	targets := make([]struct {
		ID    int64
		Title string
		URL   string
	}, 24)
	for i := range targets {
		targets[i].ID, targets[i].URL = int64(i+1), server.URL
	}
	for i, status := range CheckServices(targets) {
		if status.AppID != int64(i+1) || !status.Online || status.StatusCode != http.StatusUnauthorized {
			t.Errorf("unexpected probe status at index %d: %+v", i, status)
		}
	}
	if got := peak.Load(); got < 2 || got > 8 {
		t.Errorf("peak concurrency = %d, want 2 through 8", got)
	}
}

func TestServicesExpiresCache(t *testing.T) {
	services := NewServices()
	defer services.client.CloseIdleConnections()
	var loads int
	load := func() ([]Target, error) {
		loads++
		return nil, nil
	}
	before := time.Now()
	ctx := context.Background()
	for range 2 {
		statuses, err := services.Statuses(ctx, load)
		if err != nil || statuses == nil || len(statuses) != 0 {
			t.Fatalf("statuses = %v, %v", statuses, err)
		}
	}
	if loads != 1 || services.expires.Before(before.Add(15*time.Second)) || services.expires.After(time.Now().Add(15*time.Second)) {
		t.Fatalf("loads = %d, expiration = %v", loads, services.expires)
	}
	services.expires = before
	if _, err := services.Statuses(ctx, load); err != nil || loads != 2 {
		t.Fatalf("expired lookup: loads = %d, err = %v", loads, err)
	}
}

func TestServicesInvalidatesInFlightRefresh(t *testing.T) {
	services := NewServices()
	defer services.client.CloseIdleConnections()
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls int
	load := func() ([]Target, error) {
		calls++
		if calls == 1 {
			close(entered)
			<-release
			return []Target{{ID: 1, Title: "old", URL: "http://0.0.0.0/"}}, nil
		}
		return []Target{{ID: 2, Title: "current", URL: "http://0.0.0.0/"}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type outcome struct {
		items []ServiceStatus
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		items, err := services.Statuses(ctx, load)
		done <- outcome{items, err}
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		close(release)
		t.Fatal("refresh did not start")
	}
	services.Invalidate()
	close(release)
	result := <-done
	if result.err != nil || len(result.items) != 1 || result.items[0].AppID != 2 || result.items[0].Title != "current" || calls != 2 {
		t.Fatalf("in-flight invalidation returned %+v after %d loads", result, calls)
	}
}

func TestCheckServicesBlocksRedirectAndPrivateTargets(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "http://[::]/", http.StatusFound)
	}))
	defer server.Close()
	targets := []struct {
		ID    int64
		Title string
		URL   string
	}{{ID: 1, URL: server.URL}}
	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	if status := CheckServices(targets)[0]; status.Online || status.StatusCode != 0 || hits.Load() != 1 {
		t.Fatalf("blocked redirect = %+v, endpoint hits = %d", status, hits.Load())
	}
	t.Setenv("ALLOW_PRIVATE_TARGETS", "false")
	if status := CheckServices(targets)[0]; status.Online || status.StatusCode != 0 || hits.Load() != 1 {
		t.Fatalf("blocked private target = %+v, endpoint hits = %d", status, hits.Load())
	}
}
