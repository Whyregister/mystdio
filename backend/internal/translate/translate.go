package translate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxTextRunes = 5000

var ErrInvalidRequest = errors.New("翻译参数无效")

type Request struct {
	Text string `json:"text"`
	From string `json:"from"` // auto | zh | en | ja
	To   string `json:"to"`   // auto | zh | en | ja
}

type Response struct {
	SourceText     string `json:"sourceText"`
	TranslatedText string `json:"translatedText"`
	From           string `json:"from"`
	To             string `json:"to"`
	Provider       string `json:"provider"`
	WebURL         string `json:"webUrl"`
}

type Service struct {
	client       *http.Client
	youdaoKey    string
	youdaoSecret string
}

func NewService() *Service {
	return &Service{
		client:       &http.Client{Timeout: 8 * time.Second},
		youdaoKey:    strings.TrimSpace(os.Getenv("YOUDAO_APP_KEY")),
		youdaoSecret: strings.TrimSpace(os.Getenv("YOUDAO_APP_SECRET")),
	}
}

func (s *Service) Translate(req Request) (*Response, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, fmt.Errorf("%w，请输入要翻译的内容", ErrInvalidRequest)
	}
	if utf8.RuneCountInString(text) > maxTextRunes {
		return nil, fmt.Errorf("%w，文本不能超过 %d 个字符", ErrInvalidRequest, maxTextRunes)
	}

	from, to := resolveLangPair(text, req.From, req.To)
	if !supportedLanguage(from) || !supportedLanguage(to) {
		return nil, fmt.Errorf("%w，支持中文、英语和日语", ErrInvalidRequest)
	}
	webURL := "https://fanyi.youdao.com/"

	// 1. Official Youdao API if user configured appKey + appSecret
	if s.youdaoKey != "" && s.youdaoSecret != "" {
		if out, err := s.youdaoOfficial(text, from, to); err == nil && out != "" {
			return &Response{
				SourceText:     text,
				TranslatedText: out,
				From:           from,
				To:             to,
				Provider:       "网易有道智云 API",
				WebURL:         webURL,
			}, nil
		}
	}

	// 2. Default: Youdao free web endpoint
	if out, err := s.youdaoFree(text, from, to); err == nil && out != "" {
		return &Response{
			SourceText:     text,
			TranslatedText: out,
			From:           from,
			To:             to,
			Provider:       "网易有道免费翻译",
			WebURL:         webURL,
		}, nil
	}

	// 3. Automatic fallback: MyMemory free API so the widget stays resilient
	if out, err := s.myMemoryFallback(text, from, to); err == nil && out != "" {
		return &Response{
			SourceText:     text,
			TranslatedText: out,
			From:           from,
			To:             to,
			Provider:       "备用免费翻译 (MyMemory)",
			WebURL:         webURL,
		}, nil
	}

	return nil, fmt.Errorf("翻译服务暂时不可用，请点击右侧跳转至有道翻译网页")
}

func supportedLanguage(lang string) bool {
	return lang == "zh" || lang == "en" || lang == "ja"
}

func (s *Service) youdaoFree(text, from, to string) (string, error) {
	youdaoType := "AUTO"
	switch from + "->" + to {
	case "zh->en":
		youdaoType = "ZH_CN2EN"
	case "en->zh":
		youdaoType = "EN2ZH_CN"
	case "ja->zh":
		youdaoType = "JA2ZH_CN"
	case "zh->ja":
		youdaoType = "ZH_CN2JA"
	}

	form := url.Values{}
	form.Set("i", text)
	form.Set("type", youdaoType)
	form.Set("doctype", "json")
	form.Set("version", "2.1")
	form.Set("keyfrom", "fanyi.web")
	form.Set("ue", "UTF-8")

	req, err := http.NewRequest(http.MethodPost, "https://fanyi.youdao.com/translate", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://fanyi.youdao.com/")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed struct {
		ErrorCode       int `json:"errorCode"`
		TranslateResult [][]struct {
			Src string `json:"src"`
			Tgt string `json:"tgt"`
		} `json:"translateResult"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.ErrorCode != 0 || len(parsed.TranslateResult) == 0 {
		return "", fmt.Errorf("youdao errorCode=%d", parsed.ErrorCode)
	}

	lines := make([]string, 0, len(parsed.TranslateResult))
	for _, para := range parsed.TranslateResult {
		var b strings.Builder
		for _, seg := range para {
			b.WriteString(seg.Tgt)
		}
		lines = append(lines, b.String())
	}
	return strings.TrimSpace(strings.Join(lines, "\n")), nil
}

func (s *Service) youdaoOfficial(text, from, to string) (string, error) {
	salt := strconv.FormatInt(time.Now().UnixNano(), 10)
	curtime := strconv.FormatInt(time.Now().Unix(), 10)
	input := truncateForSign(text)
	signStr := s.youdaoKey + input + salt + curtime + s.youdaoSecret
	hash := sha256.Sum256([]byte(signStr))
	sign := hex.EncodeToString(hash[:])

	form := url.Values{}
	form.Set("q", text)
	form.Set("from", mapYoudaoOfficialLang(from))
	form.Set("to", mapYoudaoOfficialLang(to))
	form.Set("appKey", s.youdaoKey)
	form.Set("salt", salt)
	form.Set("sign", sign)
	form.Set("signType", "v3")
	form.Set("curtime", curtime)

	resp, err := s.client.PostForm("https://openapi.youdao.com/api", form)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed struct {
		ErrorCode   string   `json:"errorCode"`
		Translation []string `json:"translation"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.ErrorCode != "0" || len(parsed.Translation) == 0 {
		return "", fmt.Errorf("youdao official error=%s", parsed.ErrorCode)
	}
	return strings.Join(parsed.Translation, "\n"), nil
}

func (s *Service) myMemoryFallback(text, from, to string) (string, error) {
	pair := mapMyMemoryLang(from) + "|" + mapMyMemoryLang(to)
	endpoint := fmt.Sprintf("https://api.mymemory.translated.net/get?q=%s&langpair=%s", url.QueryEscape(text), url.QueryEscape(pair))
	resp, err := s.client.Get(endpoint)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var parsed struct {
		ResponseStatus int `json:"responseStatus"`
		ResponseData   struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256*1024)).Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.ResponseStatus != 200 || strings.TrimSpace(parsed.ResponseData.TranslatedText) == "" {
		return "", fmt.Errorf("mymemory status=%d", parsed.ResponseStatus)
	}
	return strings.TrimSpace(parsed.ResponseData.TranslatedText), nil
}

func resolveLangPair(text, from, to string) (string, string) {
	from = strings.ToLower(strings.TrimSpace(from))
	to = strings.ToLower(strings.TrimSpace(to))
	if from == "" || from == "auto" {
		if containsCJK(text) {
			from = "zh"
		} else {
			from = "en"
		}
	}
	if to == "" || to == "auto" {
		if from == "zh" {
			to = "en"
		} else {
			to = "zh"
		}
	}
	return from, to
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func truncateForSign(q string) string {
	runes := []rune(q)
	if len(runes) <= 20 {
		return q
	}
	return string(runes[:10]) + strconv.Itoa(len(runes)) + string(runes[len(runes)-10:])
}

func mapYoudaoOfficialLang(lang string) string {
	switch lang {
	case "zh":
		return "zh-CHS"
	case "en":
		return "en"
	case "ja":
		return "ja"
	default:
		return "auto"
	}
}

func mapMyMemoryLang(lang string) string {
	switch lang {
	case "zh":
		return "zh-CN"
	case "en":
		return "en"
	case "ja":
		return "ja"
	default:
		return "en"
	}
}
