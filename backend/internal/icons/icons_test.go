package icons

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const safeSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><path fill="#fff" d="M0 0h10v10z"/></svg>`

func TestParseSiteURL(t *testing.T) {
	for raw, want := range map[string]string{
		" nas:8443/":               "https://nas:8443/",
		"example.test?q=1":         "https://example.test?q=1",
		"[::1]:8443":               "https://[::1]:8443",
		"HTTP://localhost:8080/":   "http://localhost:8080/",
		"file:///invalid":          "",
		"ftp://example.test/":      "",
		"javascript:placeholder()": "",
	} {
		u, err := ParseSiteURL(raw)
		if want == "" && err == nil || want != "" && (err != nil || u.String() != want) {
			t.Errorf("ParseSiteURL(%q) = %v, %v, want %q", raw, u, err, want)
		}
	}
}

func TestSaveBytesValidatesContent(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	local, err := m.SaveBytes([]byte(safeSVG))
	if err != nil || !strings.HasSuffix(local, ".svg") {
		t.Fatalf("SaveBytes = %q, %v", local, err)
	}
	for name, invalid := range map[string]string{
		"binary":        "\x00\x02\xff\x00\x00 unknown binary",
		"html":          `<html><svg xmlns="http://www.w3.org/2000/svg"/></html>`,
		"script":        `<svg><SCRIPT/></svg>`,
		"foreignObject": `<svg><foreignObject/></svg>`,
		"event":         `<svg><path onload = "ignored"/></svg>`,
		"javascript":    `<svg><a href="jav&#x61;script:ignored"/></svg>`,
		"vbscript":      `<svg><a href="vbscript:ignored"/></svg>`,
		"data HTML":     `<svg><image href="data:text/html,ignored"/></svg>`,
		"CSS escape":    `<svg><path fill="url(\23 sample)"/></svg>`,
		"directive":     `<!DOCTYPE svg><svg/>`,
		"processing":    `<?xml-stylesheet href="site.css"?><svg/>`,
		"malformed":     `<svg><path></svg>`,
	} {
		t.Run(name, func(t *testing.T) {
			if local, err := m.SaveBytes([]byte(invalid)); err == nil {
				t.Fatalf("accepted invalid icon at %s", local)
			}
		})
	}
}

func TestDownloadValidatesBodyAndTargets(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/safe":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte(safeSVG))
		case "/unsafe.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`))
		case "/not-image.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			w.Write([]byte(`<html><body>This is not an icon</body></html>`))
		case "/redirect":
			http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
		}
	}))
	defer server.Close()
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if local, err := m.DownloadAndCache(server.URL + "/safe"); err != nil || !strings.HasSuffix(local, ".svg") {
		t.Fatalf("safe download = %q, %v", local, err)
	}
	for _, target := range []string{server.URL + "/unsafe.svg", server.URL + "/not-image.ico", server.URL + "/redirect", "file:///invalid", "http://[::ffff:169.254.169.254]/"} {
		if local, err := m.DownloadAndCache(target); err == nil {
			t.Errorf("accepted %s at %s", target, local)
		}
	}
	t.Setenv("ALLOW_PRIVATE_TARGETS", "false")
	restricted, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restricted.DownloadAndCache(server.URL + "/safe"); err == nil {
		t.Error("download to a loopback server succeeded with private targets disabled")
	}
}

func TestFetchFromSiteUsesRedirectedPageAndPrivateTargetPolicy(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/site/index.html", http.StatusFound)
		case "/site/index.html":
			w.Write([]byte(`<title>Dashboard</title><link rel="icon" href="icon.svg">`))
		case "/site/icon.svg":
			w.Write([]byte(safeSVG))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	t.Setenv("ALLOW_PRIVATE_TARGETS", "false")
	restricted, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restricted.FetchFromSite(server.URL); err == nil || hits.Load() != 0 {
		t.Fatalf("restricted HTML fetch returned %v after %d requests", err, hits.Load())
	}

	t.Setenv("ALLOW_PRIVATE_TARGETS", "true")
	manager, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result, err := manager.FetchFromSite(server.URL)
	if err != nil || result.IconType != "local" || !strings.HasSuffix(result.IconValue, ".svg") ||
		result.Title != "Dashboard" || result.Source != server.URL+"/site/icon.svg" || hits.Load() != 3 {
		t.Fatalf("HTML fetch = %+v, %v after %d requests", result, err, hits.Load())
	}
}
