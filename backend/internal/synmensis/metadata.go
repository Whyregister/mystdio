package synmensis

import (
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

type Metadata struct {
	Title     string   `json:"title"`
	Tags      []string `json:"tags"`
	Status    string   `json:"status"`
	UpdatedAt string   `json:"updatedAt"`
}

func frontmatter(lines []string, into any) int {
	if len(lines) == 0 || strings.TrimSpace(strings.TrimPrefix(lines[0], "\uFEFF")) != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if line := strings.TrimSpace(lines[i]); line == "---" || line == "..." {
			_ = yaml.Unmarshal([]byte(strings.Join(lines[1:i], "\n")), into)
			return i + 1
		}
	}
	return 0
}

// fence tracks delimiter and length, so a nested three-backtick line cannot
// close a four-backtick block.
type fence struct {
	marker byte
	length int
}

func (f *fence) inside(line string) bool {
	line = strings.TrimLeft(line, " ")
	if len(line) == 0 || (line[0] != '~' && line[0] != '`') {
		return f.length != 0
	}
	count := 1
	for count < len(line) && line[count] == line[0] {
		count++
	}
	if f.length != 0 {
		if line[0] == f.marker && count >= f.length && strings.TrimSpace(line[count:]) == "" {
			*f = fence{}
		}
		return true
	}
	if count >= 3 && (line[0] == '~' || !strings.ContainsRune(line[count:], '`')) {
		*f = fence{line[0], count}
		return true
	}
	return false
}

func ParseMetadata(name, content string) Metadata {
	lines := strings.Split(content, "\n")
	var fields struct {
		Tags                  yaml.Node
		Status, Updated, Date string
	}
	begin := frontmatter(lines, &fields)
	meta := Metadata{Title: strings.TrimSuffix(path.Base(name), path.Ext(name)), Tags: []string{}, Status: strings.ToLower(strings.TrimSpace(fields.Status)), UpdatedAt: fields.Updated}
	if meta.UpdatedAt == "" {
		meta.UpdatedAt = fields.Date
	}
	switch fields.Tags.Kind {
	case yaml.SequenceNode:
		for _, tag := range fields.Tags.Content {
			if tag.Kind == yaml.ScalarNode && tag.Value != "" {
				meta.Tags = append(meta.Tags, tag.Value)
			}
		}
	case yaml.ScalarNode:
		if fields.Tags.Value != "" {
			meta.Tags = append(meta.Tags, fields.Tags.Value)
		}
	}
	var f fence
	for _, line := range lines[begin:] {
		line = strings.TrimPrefix(line, "\uFEFF")
		if !f.inside(line) && strings.HasPrefix(line, "# ") && strings.TrimSpace(line[2:]) != "" {
			meta.Title = strings.TrimSpace(line[2:])
			break
		}
	}
	return meta
}
