package translate

import (
	"strings"
	"testing"
)

func TestResolveLangPair(t *testing.T) {
	for _, test := range []struct{ text, from, to, wantFrom, wantTo string }{
		{"中文", " Auto ", "", "zh", "en"},
		{"Hello", "", "AUTO", "en", "zh"},
		{"こんにちは", " JA ", " EN ", "ja", "en"},
	} {
		from, to := resolveLangPair(test.text, test.from, test.to)
		if from != test.wantFrom || to != test.wantTo {
			t.Errorf("resolveLangPair(%q, %q, %q) = %q, %q", test.text, test.from, test.to, from, to)
		}
	}
}

func TestYoudaoSignatureTruncatesByRune(t *testing.T) {
	short := strings.Repeat("电", 20)
	if got := truncateForSign(short); got != short {
		t.Errorf("20-rune input = %q", got)
	}
	if got := truncateForSign("一二三四五六七八九十🙂abcdefghij"); got != "一二三四五六七八九十21abcdefghij" {
		t.Errorf("21-rune input = %q", got)
	}
}

func TestProviderLanguageMappings(t *testing.T) {
	if mapYoudaoOfficialLang("zh") != "zh-CHS" || mapMyMemoryLang("zh") != "zh-CN" ||
		mapYoudaoOfficialLang("ja") != "ja" || mapMyMemoryLang("ja") != "ja" ||
		mapYoudaoOfficialLang("other") != "auto" || mapMyMemoryLang("other") != "en" {
		t.Fatal("unexpected provider language mappings")
	}
}
