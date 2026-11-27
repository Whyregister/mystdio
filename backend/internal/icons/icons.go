package icons

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"mystdio-deck/internal/targethttp"
)

type LibraryItem struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type FetchResult struct {
	IconType  string `json:"iconType"`
	IconValue string `json:"iconValue"`
	Source    string `json:"source"`
	Title     string `json:"title,omitempty"`
}

type Manager struct {
	iconDir      string
	httpClient   *http.Client
	mu           sync.RWMutex
	libraryCache []string
	libraryAt    time.Time
}

const (
	dashboardIconsTreeURL = "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons@main/metadata.json"
	dashboardIconsCDNBase = "https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/png/"
)

var builtinPopularIcons = []string{
	"github-light", "gitlab", "gitea", "docker", "portainer", "nginx", "nginx-proxy-manager",
	"cloudflare", "chatgpt", "claude-ai", "google-gemini", "youtube", "spotify", "netflix", "plex",
	"jellyfin", "emby", "grafana", "prometheus", "uptime-kuma", "home-assistant", "proxmox",
	"truenas", "synology", "nextcloud", "immich", "alist", "qbittorrent", "transmission",
	"vscode", "notion", "obsidian", "telegram", "discord", "slack", "reddit",
	"steam", "twitch", "google", "google-drive", "gmail",
	"tailscale", "wireguard", "adguard-home", "pi-hole", "vaultwarden", "bitwarden",
	"traefik", "caddy", "mysql", "postgresql", "redis", "mongodb", "minio", "jenkins",
	"kubernetes", "linux", "ubuntu", "debian", "homarr", "homepage",
}

func NewManager(iconDir string) (*Manager, error) {
	if err := os.MkdirAll(iconDir, 0o755); err != nil {
		return nil, err
	}
	return &Manager{
		iconDir:    iconDir,
		httpClient: targethttp.NewClient(8 * time.Second),
	}, nil
}

// ParseSiteURL keeps support for entering a hostname without a scheme.
func ParseSiteURL(rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	authority := rawURL
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}
	_, port, err := net.SplitHostPort(authority)
	_, portErr := strconv.ParseUint(port, 10, 16)
	bareWithPort := err == nil && portErr == nil
	bareIPv6 := strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]")
	if authority != "" && (!strings.Contains(authority, ":") || bareWithPort || bareIPv6) {
		rawURL = "https://" + rawURL
	}
	return targethttp.ParseURL(rawURL)
}

// FetchFromSite fetches the best favicon/apple-touch-icon for a target URL and caches it locally.
func (m *Manager) FetchFromSite(rawURL string) (*FetchResult, error) {
	parsed, err := ParseSiteURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	candidates := make([]string, 0, 8)
	var pageTitle string

	// 1. Parse HTML <link rel="apple-touch-icon" / "icon"> and <title>
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil); err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")
		resp, err := m.httpClient.Do(req)
		if errors.Is(err, targethttp.ErrBlockedTarget) {
			return nil, err
		}
		if err == nil {
			parsed = resp.Request.URL
			if resp.StatusCode < 400 {
				body := io.LimitReader(resp.Body, 512*1024)
				iconLinks, title := extractHTMLMeta(body, parsed)
				candidates = append(candidates, iconLinks[:min(len(iconLinks), 8)]...)
				pageTitle = title
			}
			resp.Body.Close()
		}
	}

	// 2. Standard /favicon.ico fallback
	baseOrigin := fmt.Sprintf("%s://%s", parsed.Scheme, parsed.Host)
	candidates = append(candidates, baseOrigin+"/apple-touch-icon.png", baseOrigin+"/favicon.ico")

	// 3. Third-party favicon services fallback (China-friendly first)
	host := parsed.Hostname()
	candidates = append(candidates,
		fmt.Sprintf("https://favicon.im/%s?larger=true", url.PathEscape(host)),
		fmt.Sprintf("https://api.iowen.cn/favicon/%s.png", url.PathEscape(host)),
		fmt.Sprintf("https://icons.duckduckgo.com/ip3/%s.ico", url.PathEscape(host)),
		fmt.Sprintf("https://www.google.com/s2/favicons?domain=%s&sz=128", url.QueryEscape(host)),
	)

	for _, cand := range candidates {
		localPath, err := m.downloadAndCache(ctx, cand)
		if err == nil && localPath != "" {
			return &FetchResult{
				IconType:  "local",
				IconValue: localPath,
				Source:    cand,
				Title:     pageTitle,
			}, nil
		}
	}

	return nil, fmt.Errorf("no favicon found for %s", host)
}

// DownloadAndCache downloads a remote image URL and persists it into the local icons directory.
func (m *Manager) DownloadAndCache(imageURL string) (string, error) {
	return m.downloadAndCache(context.Background(), imageURL)
}

func (m *Manager) downloadAndCache(ctx context.Context, imageURL string) (string, error) {
	u, err := targethttp.ParseURL(imageURL)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("http %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxIconBytes+1))
	if err != nil {
		return "", err
	}
	return m.SaveBytes(data)
}

// SearchLibrary searches homarr-labs/dashboard-icons metadata with a local builtin fallback.
func (m *Manager) SearchLibrary(query string, limit int) []LibraryItem {
	if limit <= 0 || limit > 60 {
		limit = 36
	}
	names := m.getLibraryNames()
	q := strings.ToLower(strings.TrimSpace(query))

	exact := make([]string, 0)
	prefix := make([]string, 0)
	contains := make([]string, 0)

	for _, name := range names {
		if q == "" {
			prefix = append(prefix, name)
			if len(prefix) >= limit {
				break
			}
			continue
		}
		lower := strings.ToLower(name)
		switch {
		case lower == q:
			exact = append(exact, name)
		case strings.HasPrefix(lower, q):
			prefix = append(prefix, name)
		case strings.Contains(lower, q):
			contains = append(contains, name)
		}
	}

	merged := make([]string, 0, len(exact)+len(prefix)+len(contains))
	merged = append(merged, exact...)
	merged = append(merged, prefix...)
	merged = append(merged, contains...)
	if len(merged) > limit {
		merged = merged[:limit]
	}

	out := make([]LibraryItem, 0, len(merged))
	for _, n := range merged {
		out = append(out, LibraryItem{
			Name: n,
			URL:  dashboardIconsCDNBase + n + ".png",
		})
	}
	return out
}

func (m *Manager) getLibraryNames() []string {
	m.mu.RLock()
	if len(m.libraryCache) > 0 && time.Since(m.libraryAt) < 12*time.Hour {
		names := m.libraryCache
		m.mu.RUnlock()
		return names
	}
	m.mu.RUnlock()

	// Fetch remote metadata.json from jsDelivr (keyed by icon slug)
	req, err := http.NewRequest(http.MethodGet, dashboardIconsTreeURL, nil)
	if err == nil {
		resp, err := m.httpClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 {
				var raw map[string]json.RawMessage
				if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&raw); err == nil && len(raw) > 50 {
					names := make([]string, 0, len(raw))
					for k := range raw {
						names = append(names, k)
					}
					sort.Strings(names)
					m.mu.Lock()
					m.libraryCache = names
					m.libraryAt = time.Now()
					m.mu.Unlock()
					return names
				}
			}
		}
	}

	return builtinPopularIcons
}

func extractHTMLMeta(r io.Reader, base *url.URL) ([]string, string) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, ""
	}
	var highPriority []string
	var normalPriority []string
	var title string

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "title":
				if title == "" && n.FirstChild != nil {
					title = strings.TrimSpace(n.FirstChild.Data)
				}
			case "link":
				var rel, href string
				for _, attr := range n.Attr {
					switch strings.ToLower(attr.Key) {
					case "rel":
						rel = strings.ToLower(attr.Val)
					case "href":
						href = strings.TrimSpace(attr.Val)
					}
				}
				if href != "" && strings.Contains(rel, "icon") {
					if resolved, err := base.Parse(href); err == nil {
						if strings.Contains(rel, "apple-touch-icon") || strings.HasSuffix(strings.ToLower(href), ".svg") {
							highPriority = append(highPriority, resolved.String())
						} else {
							normalPriority = append(normalPriority, resolved.String())
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return append(highPriority, normalPriority...), title
}
