package todo

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	nearTerm = "近期"
	done     = "已完成"
)

type Operation struct {
	Op        string `json:"op"`
	Section   string `json:"section,omitempty"`
	Text      string `json:"text,omitempty"`
	LineIndex int    `json:"lineIndex,omitempty"`
	RawLine   string `json:"rawLine,omitempty"`
	Completed bool   `json:"completed,omitempty"`
}

var (
	lineEndings  = strings.NewReplacer("\r\n", "\n", "\r", "\n")
	headingLine  = regexp.MustCompile(`^ {0,3}##(?:[ \t]+(.*)|$)`)
	headingClose = regexp.MustCompile(`(?:^|[ \t]+)#+[ \t]*$`)
	taskLine     = regexp.MustCompile(`^([ \t]*)[-+*][ \t]+\[[ xX]\](?:[ \t]+(.*)|$)`)
	placeholder  = regexp.MustCompile(`^- \[ \]\s*<!--.*-->\s*$`)
)

func NormalizeMarkdown(content string) string {
	content = strings.TrimLeft(content, "\ufeff")
	return strings.TrimRight(lineEndings.Replace(content), "\n") + "\n"
}

func validateOperations(ops []Operation) error {
	if len(ops) == 0 || len(ops) > 50 {
		return ErrInvalidOperation
	}
	for i, op := range ops {
		valid := !strings.ContainsAny(op.Section, "\r\n") &&
			(op.Section == "" || sectionName("## "+op.Section) == op.Section)
		switch op.Op {
		case "add":
			text := taskText(op.Text)
			valid = valid && text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= 500
		case "toggle", "delete":
			valid = valid && !strings.ContainsAny(op.RawLine, "\r\n") && taskLine.MatchString(op.RawLine)
		default:
			valid = false
		}
		if !valid {
			return fmt.Errorf("%w at index %d", ErrInvalidOperation, i)
		}
	}
	return nil
}

func taskText(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(lineEndings.Replace(text), "\n", " "))
}

// applyOperations edits line spans. Text outside those spans retains its original spelling and spacing.
func applyOperations(content string, ops []Operation) (string, error) {
	content = strings.TrimSuffix(NormalizeMarkdown(content), "\n")
	var lines []string
	if content != "" {
		lines = strings.Split(content, "\n")
	}
	for _, op := range ops {
		if op.Op == "add" {
			section := op.Section
			if section == "" {
				section = nearTerm
			}
			lines = insertTask(lines, section, []string{"- [ ] " + taskText(op.Text)}, false)
			continue
		}

		start, end := findTask(lines, op)
		if start < 0 {
			return "", ErrTargetNotFound
		}
		if op.Op == "delete" {
			lines = replaceLines(lines, start, end, nil)
			continue
		}
		block := append([]string(nil), lines[start:end]...)
		task := taskLine.FindStringSubmatch(block[0])
		marker, section := "- [ ] ", nearTerm
		if op.Completed {
			marker, section = "- [x] ", done
		}
		block[0] = task[1] + marker + task[2]
		lines = replaceLines(lines, start, end, nil)
		lines = insertTask(lines, section, block, op.Completed)
	}
	return NormalizeMarkdown(strings.Join(lines, "\n")), nil
}

func findTask(lines []string, op Operation) (int, int) {
	start, distance := -1, len(lines)+1
	hint := max(-1, min(op.LineIndex, len(lines)))
	section := ""
	infoByLine := inspectLines(lines)
	for i, info := range infoByLine {
		if info.heading {
			section = info.section
		}
		if !info.editable || (op.Section != "" && section != op.Section) || lines[i] != op.RawLine {
			continue
		}
		delta := max(i-hint, hint-i)
		if delta < distance {
			start, distance = i, delta
		}
	}
	if start < 0 {
		return -1, -1
	}
	end, indent := start+1, indentation(lines[start])
	for end < len(lines) && !infoByLine[end].heading && indentation(lines[end]) > indent {
		end++
	}
	return start, end
}

func insertTask(lines []string, section string, block []string, atTop bool) []string {
	start, end := -1, len(lines)
	for i, info := range inspectLines(lines) {
		if !info.heading {
			continue
		}
		if start >= 0 {
			end = i
			break
		}
		if info.section == section {
			start = i + 1
		}
	}
	if start < 0 {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, "## "+section)
		return append(lines, block...)
	}
	if atTop {
		if start < end && isBlank(lines[start]) {
			start++
		}
		return replaceLines(lines, start, start, block)
	}
	for end > start && isBlank(lines[end-1]) {
		end--
	}
	first := start
	for first < end && isBlank(lines[first]) {
		first++
	}
	if first+1 == end && placeholder.MatchString(lines[first]) {
		return replaceLines(lines, first, end, block)
	}
	return replaceLines(lines, end, end, block)
}

func replaceLines(lines []string, start, end int, block []string) []string {
	result := make([]string, 0, len(lines)-(end-start)+len(block))
	result = append(result, lines[:start]...)
	result = append(result, block...)
	return append(result, lines[end:]...)
}

func isBlank(line string) bool {
	return strings.TrimSpace(line) == ""
}

func indentation(line string) int {
	columns := 0
	for _, character := range line {
		switch character {
		case ' ':
			columns++
		case '\t':
			columns += 4 - columns%4
		default:
			return columns
		}
	}
	return columns
}

type lineInfo struct {
	heading  bool
	section  string
	editable bool
}

func sectionName(line string) string {
	if match := headingLine.FindStringSubmatch(line); match != nil {
		return strings.TrimSpace(headingClose.ReplaceAllString(match[1], ""))
	}
	return ""
}

// Ignore apparent headings and tasks inside fenced examples and multiline HTML comments.
func inspectLines(lines []string) []lineInfo {
	result := make([]lineInfo, len(lines))
	inComment := false
	var fence string
	for i, line := range lines {
		marker, rest := fenceMarker(line)
		if fence != "" {
			if strings.HasPrefix(marker, fence) && isBlank(rest) {
				fence = ""
			}
			continue
		}
		if !inComment {
			if marker != "" && (marker[0] == '~' || !strings.ContainsRune(rest, '`')) {
				fence = marker
				continue
			}
			result[i] = lineInfo{headingLine.MatchString(line), sectionName(line), true}
		}
		inComment = scanComments(line, inComment)
	}
	return result
}

func fenceMarker(line string) (string, string) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || (trimmed[0] != '~' && trimmed[0] != '`') {
		return "", ""
	}
	n := len(trimmed) - len(strings.TrimLeft(trimmed, trimmed[:1]))
	if n < 3 {
		return "", ""
	}
	return trimmed[:n], trimmed[n:]
}

func scanComments(line string, open bool) bool {
	for {
		marker := "<!--"
		if open {
			marker = "-->"
		}
		_, after, found := strings.Cut(line, marker)
		if !found {
			return open
		}
		line, open = after, !open
	}
}

func commitMessage(ops []Operation) string {
	if len(ops) != 1 {
		return fmt.Sprintf("todo(deck): update %d tasks", len(ops))
	}
	op := ops[0]
	verb, summary := "add", op.Text
	if op.Op != "add" {
		summary = taskLine.FindStringSubmatch(op.RawLine)[2]
		switch {
		case op.Op == "delete":
			verb = "remove"
		case op.Completed:
			verb = "complete"
		default:
			verb = "reopen"
		}
	}
	runes := []rune(strings.Join(strings.Fields(summary), " "))
	if len(runes) > 72 {
		runes = append(runes[:71], '…')
	}
	return strings.TrimSpace("todo(deck): " + verb + " " + string(runes))
}
