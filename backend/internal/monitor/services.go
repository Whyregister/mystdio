package monitor

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"mystdio-deck/internal/targethttp"
)

const (
	serviceCacheTTL = 15 * time.Second
	probeTimeout    = 4 * time.Second
	probeWorkers    = 8
)

type Target = struct {
	ID    int64
	Title string
	URL   string
}

type Services struct {
	client *http.Client

	mu         sync.Mutex
	generation uint64
	expires    time.Time
	results    []ServiceStatus
	pending    *serviceRefresh
}

type serviceRefresh struct {
	done       chan struct{}
	cancel     context.CancelFunc
	generation uint64
	results    []ServiceStatus
	err        error
}

func NewServices() *Services {
	return &Services{client: targethttp.NewClient(probeTimeout)}
}

func (s *Services) Statuses(ctx context.Context, load func() ([]Target, error)) ([]ServiceStatus, error) {
	for ctx.Err() == nil {
		s.mu.Lock()
		if time.Now().Before(s.expires) {
			results := slices.Clone(s.results)
			s.mu.Unlock()
			return results, nil
		}
		refresh := s.pending
		if refresh == nil {
			// The refresh is shared by all requests, even if the first caller disconnects.
			probeCtx, cancel := context.WithCancel(context.Background())
			refresh = &serviceRefresh{done: make(chan struct{}), cancel: cancel, generation: s.generation}
			s.pending = refresh
			go s.refresh(probeCtx, refresh, load)
		}
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-refresh.done:
			s.mu.Lock()
			current := refresh.generation == s.generation
			s.mu.Unlock()
			if current {
				return slices.Clone(refresh.results), refresh.err
			}
		}
	}
	return nil, ctx.Err()
}

func (s *Services) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	s.expires = time.Time{}
	s.results = nil
	if s.pending != nil {
		s.pending.cancel()
	}
}

func (s *Services) refresh(ctx context.Context, refresh *serviceRefresh, load func() ([]Target, error)) {
	defer refresh.cancel()
	targets, err := load()
	var results []ServiceStatus
	if err == nil {
		results = checkServices(ctx, s.client, targets)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	refresh.results, refresh.err = results, err
	if err == nil && refresh.generation == s.generation {
		s.results = results
		s.expires = time.Now().Add(serviceCacheTTL)
	}
	s.pending = nil
	close(refresh.done)
}

func CheckServices(targets []Target) []ServiceStatus {
	client := targethttp.NewClient(probeTimeout)
	defer client.CloseIdleConnections()
	return checkServices(context.Background(), client, targets)
}

func checkServices(ctx context.Context, client *http.Client, targets []Target) []ServiceStatus {
	results := make([]ServiceStatus, len(targets))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(probeWorkers, len(targets)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = probe(ctx, client, targets[i])
			}
		}()
	}
schedule:
	for i := range targets {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break schedule
		}
	}
	close(jobs)
	wg.Wait()
	return results
}

func probe(ctx context.Context, client *http.Client, target Target) ServiceStatus {
	start := time.Now()
	status := ServiceStatus{
		AppID:     target.ID,
		Title:     target.Title,
		URL:       target.URL,
		CheckedAt: start.UnixMilli(),
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return status
	}
	req.Header.Set("User-Agent", "MyStdio-Deck-Monitor/1.0")
	resp, err := client.Do(req)
	status.LatencyMs = time.Since(start).Milliseconds()
	if err == nil {
		status.StatusCode = resp.StatusCode
		status.Online = resp.StatusCode >= 200 && resp.StatusCode < 500
		resp.Body.Close()
	}
	return status
}
