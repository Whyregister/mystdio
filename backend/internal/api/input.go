package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"mystdio-deck/internal/db"
	"mystdio-deck/internal/targethttp"
)

const maxURLBytes = 4096

func decodeJSON(c *gin.Context, dst any, maxBytes int64) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(struct{})); err != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

func validateAppFields(app db.AppPatch) error {
	for _, field := range []struct {
		name  string
		value *string
		limit int
	}{
		{"标题", app.Title, 200}, {"分组", app.GroupName, 200}, {"描述", app.Description, 4096},
		{"图标类型", app.IconType, 16}, {"图标颜色", app.IconColor, 512},
	} {
		if field.value == nil {
			continue
		}
		*field.value = strings.TrimSpace(*field.value)
		if utf8.RuneCountInString(*field.value) > field.limit {
			return fmt.Errorf("%s不能超过 %d 个字符", field.name, field.limit)
		}
	}
	if app.Title != nil && *app.Title == "" {
		return errors.New("标题不能为空")
	}
	if app.URL != nil {
		*app.URL = strings.TrimSpace(*app.URL)
		if _, err := targethttp.ParseURL(*app.URL); err != nil || len(*app.URL) > maxURLBytes {
			return errors.New("请输入有效的 HTTP 或 HTTPS 网址")
		}
	}
	if app.IconType != nil {
		switch *app.IconType {
		case "", "url", "local", "library", "letter", "emoji":
		default:
			return errors.New("图标类型不受支持")
		}
	}
	if app.IconValue != nil {
		*app.IconValue = strings.TrimSpace(*app.IconValue)
		limit := 8192
		if len(*app.IconValue) >= 5 && strings.EqualFold((*app.IconValue)[:5], "data:") {
			limit = 3 << 20
		}
		if len(*app.IconValue) > limit {
			return errors.New("图标内容过长")
		}
	}
	return nil
}
