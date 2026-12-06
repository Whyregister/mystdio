package icons

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const MaxIconBytes = 2 << 20

var ErrInvalidIcon = errors.New("unsupported, unsafe, or oversized icon")

func (m *Manager) SaveBytes(data []byte) (string, error) {
	ext, _, err := iconFormat(data)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + ext
	file, err := os.CreateTemp(m.iconDir, ".icon-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(file.Name(), filepath.Join(m.iconDir, name)); err != nil {
		return "", err
	}
	return "/uploads/icons/" + name, nil
}

// ServeFile also validates legacy icons written before upload validation was introduced.
func ServeFile(w http.ResponseWriter, r *http.Request, dir, name string) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox")
	if !filepath.IsLocal(name) || strings.ContainsAny(name, `/\:`) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxIconBytes {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxIconBytes+1))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, mime, err := iconFormat(data)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	http.ServeContent(w, r, name, info.ModTime(), bytes.NewReader(data))
}

func iconFormat(data []byte) (ext, mime string, err error) {
	if len(data) == 0 || len(data) > MaxIconBytes {
		return "", "", ErrInvalidIcon
	}
	mime = http.DetectContentType(data)
	switch mime {
	case "image/png":
		return ".png", mime, nil
	case "image/jpeg":
		return ".jpg", mime, nil
	case "image/gif":
		return ".gif", mime, nil
	case "image/webp":
		return ".webp", mime, nil
	case "image/x-icon":
		return ".ico", mime, nil
	}
	if isSafeSVG(data) {
		return ".svg", "image/svg+xml", nil
	}
	return "", "", ErrInvalidIcon
}

func isSafeSVG(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		return false
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	const svgNamespace = "http://www.w3.org/2000/svg"
	var rootSeen, declarationSeen bool
	var depth, styleDepth int
	var style strings.Builder
	for {
		token, err := decoder.Token()
		if err != nil {
			return err == io.EOF && rootSeen && depth == 0
		}
		switch item := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if rootSeen || item.Name.Local != "svg" || (item.Name.Space != "" && item.Name.Space != svgNamespace) {
					return false
				}
				rootSeen = true
			}
			depth++
			if styleDepth != 0 {
				return false
			}
			switch strings.ToLower(item.Name.Local) {
			case "script", "foreignobject", "animate", "set":
				return false
			case "style":
				styleDepth = depth
			}
			for _, attr := range item.Attr {
				name := strings.ToLower(attr.Name.Local)
				// CSS escapes in presentation attributes can hide URI schemes.
				if strings.HasPrefix(name, "on") || unsafeSVGValue(attr.Value) || strings.Contains(attr.Value, `\`) {
					return false
				}
			}
		case xml.EndElement:
			if depth == styleDepth {
				if unsafeSVGValue(style.String()) || strings.Contains(style.String(), `\`) {
					return false
				}
				styleDepth = 0
				style.Reset()
			}
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(item)) != 0 {
				return false
			}
			if styleDepth != 0 {
				style.Write(item)
			}
		case xml.Directive:
			return false
		case xml.ProcInst:
			if item.Target != "xml" || rootSeen || declarationSeen {
				return false
			}
			declarationSeen = true
		}
	}
}

func unsafeSVGValue(value string) bool {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, value)
	return strings.Contains(normalized, "javascript:") || strings.Contains(normalized, "vbscript:") ||
		strings.Contains(normalized, "data:text/html") || strings.Contains(normalized, "data:application/xhtml+xml") ||
		strings.Contains(normalized, "data:image/svg+xml")
}
