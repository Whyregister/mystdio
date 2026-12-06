package synmensis

import (
	"context"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"path"
	"strings"
	"time"
	"unicode"
)

type NoteRequest struct {
	Title   string   `json:"title"`
	Tags    []string `json:"tags"`
	Content string   `json:"content"`
	Target  string   `json:"target"`
}

func cleanSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range title {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("/\\<>:\"|?*", r) {
			dash = b.Len() > 0
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteRune(r)
		if b.Len() >= 150 {
			break
		}
	}
	slug := strings.Trim(b.String(), ".- ")
	if slug == "" || IsIndexFile(slug+".md") {
		slug = "note"
	}
	if _, err := NormalizePath(slug + ".md"); err != nil {
		slug = "note-" + slug
	}
	return slug
}

func (e *Engine) CreateQuickNote(ctx context.Context, policy Policy, req NoteRequest) (*FileDocument, error) {
	return e.createNote(ctx, req, "afflatus", false, policy.CanWebWrite, time.Now())
}

func (e *Engine) CreateGPTInboxNote(ctx context.Context, policy Policy, req NoteRequest) (*FileDocument, error) {
	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = "inbox"
	}
	if _, err := NormalizePath(target); err != nil || strings.Contains(target, "/") {
		return nil, ErrForbidden
	}
	return e.createNote(ctx, req, target, true, policy.CanGPTWrite, time.Now())
}

func (e *Engine) createNote(ctx context.Context, req NoteRequest, target string, gpt bool, allowed func(string) bool, now time.Time) (*FileDocument, error) {
	body := strings.ReplaceAll(strings.ReplaceAll(req.Content, "\r\n", "\n"), "\r", "\n")
	if strings.TrimSpace(body) == "" {
		return nil, ErrInvalid
	}
	title := strings.Join(strings.FieldsFunc(strings.TrimSpace(req.Title), unicode.IsControl), " ")
	if title == "" {
		first, _, _ := strings.Cut(body, "\n")
		runes := []rune(strings.TrimSpace(first))
		title = string(runes[:min(24, len(runes))])
	}
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
	if title == "" {
		title = "闪念-" + now.Format("2006-01-02-1504")
	}
	if len(title) > 1000 || len(req.Tags) > 50 {
		return nil, ErrInvalid
	}
	tags := []string{}
	for _, tag := range req.Tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			if len(tag) > 120 || strings.IndexFunc(tag, unicode.IsControl) >= 0 {
				return nil, ErrInvalid
			}
			tags = append(tags, tag)
		}
	}
	tagList := yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, tag := range tags {
		tagList.Content = append(tagList.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: tag})
	}
	raw, err := yaml.Marshal(&tagList)
	if err != nil {
		return nil, err
	}
	rawTags := strings.TrimSpace(string(raw))
	date := now.Format("2006-01-02")
	slug := cleanSlug(title)
	message := "note(deck): " + title
	content := fmt.Sprintf("---\ntags: %s\nupdated: %s\n---\n\n# %s\n\n%s", rawTags, date, title, body)
	if gpt {
		message = "inbox(gpt): " + title
		if target != "afflatus" {
			slug = now.Format("2006-01-02_150405") + "_gpt_" + slug
			content = fmt.Sprintf("---\ndate: %s\nsource: [chatgpt]\ntags: %s\nupdated: %s\n---\n\n# %s\n\n记录时间：%s\n\n%s",
				date, rawTags, date, title, now.Format("2006-01-02 15:04:05"), body)
		}
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for attempt := 0; attempt < 20; attempt++ {
		name := slug
		if attempt > 0 {
			name += "-" + now.Format("150405")
			if attempt > 1 {
				name += fmt.Sprintf("-%d", attempt)
			}
		}
		name = path.Join(target, name+".md")
		if !allowed(name) {
			return nil, ErrForbidden
		}
		doc, err := e.write(ctx, name, content, "", message)
		if !errors.Is(err, ErrConflict) {
			return doc, err
		}
	}
	return nil, ErrConflict
}
