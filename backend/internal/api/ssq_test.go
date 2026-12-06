package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLatestSsqDrawKeepsLastGoodResult(t *testing.T) {
	const result = `{"state":0,"result":[{"code":"2026137","date":"2026-11-29(日)","red":"02,07,09,12,18,29","blue":"12","detailsLink":"/c/2026/11/29/674755.shtml"}]}`
	calls := 0
	body := result
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(body))
	}))
	defer upstream.Close()

	now := time.Now()
	service := &ssqService{client: upstream.Client(), endpoint: upstream.URL, now: func() time.Time { return now }}
	draw, err := service.latest()
	if err != nil || draw.Code != "2026137" || draw.Date != "2026-11-29" || draw.Red[0] != "02" ||
		draw.Blue != "12" || draw.AnnouncementURL != "https://www.cwl.gov.cn/c/2026/11/29/674755.shtml" || draw.Stale {
		t.Fatalf("unexpected draw: %+v, %v", draw, err)
	}
	if _, err := service.latest(); err != nil || calls != 1 {
		t.Fatalf("expected a cached draw, got %d calls and %v", calls, err)
	}

	now = now.Add(10 * time.Minute)
	body = `{"state":0,"result":[{"code":"2026138","date":"2026-12-01(二)","red":"02,02,09,12,18,29","blue":"12"}]}`
	draw, err = service.latest()
	if err != nil || draw.Code != "2026137" || !draw.Stale {
		t.Fatalf("expected the last good draw, got %+v, %v", draw, err)
	}
	if _, err := service.latest(); err != nil || calls != 2 {
		t.Fatalf("expected failure backoff, got %d calls and %v", calls, err)
	}

	now = now.Add(time.Minute)
	body = `{"state":0,"result":[{"code":"2026138","date":"2026-12-01(二)","red":"01,07,14,17,24,32","blue":"03","detailsLink":"//example.com/unsafe"}]}`
	draw, err = service.latest()
	if err != nil || draw.Code != "2026138" || draw.Stale || draw.AnnouncementURL != "" {
		t.Fatalf("expected the new draw without an unsafe announcement link, got %+v, %v", draw, err)
	}
}

func TestLatestSsqDrawRouteReportsUpstreamFailure(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer upstream.Close()

	server := NewServer(nil, nil, nil, nil, "", "", nil, nil)
	server.ssq = &ssqService{client: upstream.Client(), endpoint: upstream.URL, now: time.Now}
	response := httptest.NewRecorder()
	server.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/lottery/ssq/latest", nil))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", response.Code, response.Body)
	}
}
