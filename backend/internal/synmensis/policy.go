package synmensis

import (
	"errors"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrPath      = errors.New("无效的库内路径")
	ErrForbidden = errors.New("此路径不允许操作")
	ErrInvalid   = errors.New("请求数据无效")
)

func NormalizePath(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsAny(raw, "\\<>:\"|?*") || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", ErrPath
	}
	for _, segment := range strings.Split(raw, "/") {
		if segment == "" || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
			return "", ErrPath
		}
		base, _, _ := strings.Cut(segment, ".")
		base = strings.ToUpper(strings.TrimRight(base, " "))
		if slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$"}, base) ||
			((strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && len([]rune(base)) == 4 && strings.ContainsRune("123456789¹²³", []rune(base)[3])) {
			return "", ErrPath
		}
	}
	return raw, nil
}

func IsIndexFile(p string) bool { return strings.EqualFold(path.Base(p), "_index.md") }

func markdown(p string) bool { return strings.EqualFold(path.Ext(p), ".md") }

func topDir(p string) string {
	dir, _, found := strings.Cut(p, "/")
	if !found {
		return ""
	}
	return dir
}

type Policy struct {
	WebAllowSystemWrite bool     `json:"webAllowSystemWrite"`
	GPTEnabled          bool     `json:"gptEnabled"`
	GPTReadDirs         []string `json:"gptReadDirs"`
	GPTAllowRootDocs    bool     `json:"gptAllowRootDocs"`
	GPTAllowDailyRead   bool     `json:"gptAllowDailyRead"`
	GPTAllowSystemRead  bool     `json:"gptAllowSystemRead"`
	GPTWriteDirs        []string `json:"gptWriteDirs"`
	GPTMaxDocChars      int      `json:"gptMaxDocChars"`
	PublicBaseURL       string   `json:"publicBaseUrl"`
}

func DefaultPolicy() Policy {
	return Policy{
		GPTEnabled: true, GPTReadDirs: []string{"wiki", "prompt", "project", "role", "afflatus", "inbox", "advice", "daily"},
		GPTAllowRootDocs: true, GPTAllowDailyRead: !strings.EqualFold(strings.TrimSpace(os.Getenv("GPT_ALLOW_DAILY")), "false"),
		GPTWriteDirs: []string{"inbox"}, GPTMaxDocChars: 12000,
	}
}

func (p *Policy) Validate() error {
	if p.GPTMaxDocChars < 2000 || p.GPTMaxDocChars > 50000 {
		return ErrInvalid
	}
	for _, dirs := range [][]string{p.GPTReadDirs, p.GPTWriteDirs} {
		for _, dir := range dirs {
			if _, err := NormalizePath(dir); err != nil || strings.Contains(dir, "/") || strings.EqualFold(dir, "_system") || IsIndexFile(dir) {
				return ErrInvalid
			}
		}
	}
	if p.GPTReadDirs == nil {
		p.GPTReadDirs = []string{}
	}
	if p.GPTWriteDirs == nil {
		p.GPTWriteDirs = []string{}
	}
	p.PublicBaseURL = strings.TrimRight(strings.TrimSpace(p.PublicBaseURL), "/")
	if p.PublicBaseURL != "" && !ValidPublicURL(p.PublicBaseURL) {
		return ErrInvalid
	}
	return nil
}

func ValidPublicURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Path == ""
}

func (p Policy) CanWebRead(name string) bool {
	_, err := NormalizePath(name)
	return err == nil
}

func (p Policy) CanWebWrite(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return p.CanWebRead(name) && !IsIndexFile(name) &&
		(ext == ".md" || ext == ".txt" || ext == ".markdown") &&
		(!strings.EqualFold(topDir(name), "_system") || p.WebAllowSystemWrite)
}

func (p Policy) CanGPTRead(name string) bool {
	if !p.CanWebRead(name) {
		return false
	}
	dir := topDir(name)
	switch {
	case dir == "":
		return markdown(name) && p.GPTAllowRootDocs
	case strings.EqualFold(dir, "_system"):
		return p.GPTAllowSystemRead
	case strings.EqualFold(dir, "daily") && !p.GPTAllowDailyRead:
		return false
	default:
		return slices.Contains(p.GPTReadDirs, dir)
	}
}

func (p Policy) CanGPTWrite(name string) bool {
	dir := topDir(name)
	return p.CanWebRead(name) && markdown(name) && !IsIndexFile(name) &&
		dir != "" && !strings.EqualFold(dir, "_system") && slices.Contains(p.GPTWriteDirs, dir)
}
