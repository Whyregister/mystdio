package synmensis

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

type ReviewSummary struct {
	Path           string `json:"path"`
	Date           string `json:"date"`
	Status         string `json:"status"`
	TotalProposals int    `json:"totalProposals"`
	PendingCount   int    `json:"pendingCount"`
	AcceptedCount  int    `json:"acceptedCount"`
	RejectedCount  int    `json:"rejectedCount"`
	AmbiguousCount int    `json:"ambiguousCount"`
}

type ReviewProposal struct {
	Index         int    `json:"index"`
	Heading       string `json:"heading"`
	Decision      string `json:"decision"`
	Op            string `json:"op"`
	Target        string `json:"target"`
	Reason        string `json:"reason"`
	Source        string `json:"source"`
	SuggestionRaw string `json:"suggestionRaw"`
	AcceptLine    int    `json:"acceptLine"`
	RejectLine    int    `json:"rejectLine"`
}

type ReviewAppendix struct {
	Heading string `json:"heading"`
	Content string `json:"content"`
}

type Review struct {
	ReviewSummary
	SHA        string           `json:"sha"`
	Source     []string         `json:"source"`
	Proposals  []ReviewProposal `json:"proposals"`
	Appendices []ReviewAppendix `json:"appendices"`
}

type Decision struct {
	Index    int    `json:"index"`
	Decision string `json:"decision"`
}

var checkbox = regexp.MustCompile(`^ {0,3}- \[([ xX])\][ \t]+(采纳|拒绝)[ \t]*\r?$`)

func isReview(name string) bool {
	_, err := NormalizePath(name)
	return err == nil && topDir(name) == "inbox" && strings.HasSuffix(name, "_确认单.md")
}

func ParseReview(name, sha, content string) Review {
	lines := strings.Split(content, "\n")
	var fields struct {
		Date, Status string
		Source       []string
	}
	begin := frontmatter(lines, &fields)
	review := Review{
		ReviewSummary: ReviewSummary{Path: name, Date: fields.Date, Status: fields.Status},
		SHA:           sha, Source: fields.Source, Proposals: []ReviewProposal{}, Appendices: []ReviewAppendix{},
	}
	if review.Source == nil {
		review.Source = []string{}
	}
	type section struct {
		start   int
		heading string
	}
	var sections []section
	outside := make([]bool, len(lines))
	var f fence
	for i := begin; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		if f.inside(line) {
			continue
		}
		outside[i] = true
		if strings.HasPrefix(line, "## ") && strings.TrimSpace(line[3:]) != "" {
			sections = append(sections, section{i, strings.TrimSpace(line[3:])})
		}
	}
	for i, sec := range sections {
		end := len(lines)
		if i+1 < len(sections) {
			end = sections[i+1].start
		}
		proposal := ReviewProposal{Heading: sec.heading, AcceptLine: -1, RejectLine: -1}
		accept, reject := false, false
		suggestionFound := false
		for j := sec.start + 1; j < end; j++ {
			if !outside[j] {
				continue
			}
			line := strings.TrimSpace(lines[j])
			if matched := checkbox.FindStringSubmatch(lines[j]); matched != nil {
				if matched[2] == "采纳" && proposal.AcceptLine < 0 {
					proposal.AcceptLine, accept = j, matched[1] != " "
				} else if matched[2] == "拒绝" && proposal.RejectLine < 0 {
					proposal.RejectLine, reject = j, matched[1] != " "
				}
				continue
			}
			if suggestionFound {
				continue
			}
			field, value, found := strings.Cut(line, "：")
			if !found {
				continue
			}
			switch field {
			case "- 操作":
				proposal.Op = strings.TrimSpace(value)
			case "- 目标":
				proposal.Target = strings.TrimSpace(value)
			case "- 理由":
				proposal.Reason = strings.TrimSpace(value)
			case "- 来源":
				proposal.Source = strings.TrimSpace(value)
			case "- 建议内容":
				suggestionFound = true
				_, inline, _ := strings.Cut(strings.TrimSuffix(lines[j], "\r"), "：")
				proposal.SuggestionRaw = strings.TrimPrefix(inline, " ")
				if j+1 < end {
					if proposal.SuggestionRaw != "" {
						proposal.SuggestionRaw += "\n"
					}
					proposal.SuggestionRaw += strings.Join(lines[j+1:end], "\n")
				}
			}

		}
		if proposal.AcceptLine < 0 || proposal.RejectLine < 0 {
			review.Appendices = append(review.Appendices, ReviewAppendix{sec.heading, strings.Join(lines[sec.start+1:end], "\n")})
			continue
		}
		proposal.Index = len(review.Proposals) + 1
		switch {
		case accept && reject:
			proposal.Decision = "ambiguous"
			review.AmbiguousCount++
		case accept:
			proposal.Decision = "accepted"
			review.AcceptedCount++
		case reject:
			proposal.Decision = "rejected"
			review.RejectedCount++
		default:
			proposal.Decision = "pending"
			review.PendingCount++
		}
		review.Proposals = append(review.Proposals, proposal)
	}
	review.TotalProposals = len(review.Proposals)
	return review
}

func (e *Engine) Review(ctx context.Context, name string) (Review, error) {
	if !isReview(name) {
		return Review{}, ErrPath
	}
	doc, err := e.RepoStore.ReadFile(ctx, name, "")
	if err != nil {
		return Review{}, err
	}
	return ParseReview(doc.Path, doc.SHA, doc.Content), nil
}

func (e *Engine) ListReviews(ctx context.Context) ([]ReviewSummary, error) {
	_, tree, err := e.RepoStore.ListTree(ctx)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, item := range tree {
		if item.Regular() && isReview(item.Path) {
			names = append(names, item.Path)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	out := make([]ReviewSummary, 0, len(names))
	for _, name := range names {
		review, err := e.Review(ctx, name)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, review.ReviewSummary)
	}
	return out, nil
}

func applyDecision(line string, checked bool) string {
	at := checkbox.FindStringSubmatchIndex(line)[2]
	marker := " "
	if checked {
		marker = "x"
	}
	return line[:at] + marker + line[at+1:]
}

func (e *Engine) DecideReview(ctx context.Context, name, expectedSHA string, choices []Decision) (*FileDocument, error) {
	if !isReview(name) {
		return nil, ErrPath
	}
	if expectedSHA == "" || len(choices) == 0 {
		return nil, ErrInvalid
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	doc, err := e.RepoStore.ReadFile(ctx, name, "")
	if errors.Is(err, ErrNotFound) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if doc.SHA != expectedSHA {
		return doc, ErrConflict
	}
	review := ParseReview(doc.Path, doc.SHA, doc.Content)
	lines := strings.Split(doc.Content, "\n")
	seen := map[int]bool{}
	for _, choice := range choices {
		if choice.Index < 1 || choice.Index > len(review.Proposals) || seen[choice.Index] {
			return nil, ErrInvalid
		}
		if choice.Decision != "accept" && choice.Decision != "reject" && choice.Decision != "pending" {
			return nil, ErrInvalid
		}
		seen[choice.Index] = true
		proposal := review.Proposals[choice.Index-1]
		lines[proposal.AcceptLine] = applyDecision(lines[proposal.AcceptLine], choice.Decision == "accept")
		lines[proposal.RejectLine] = applyDecision(lines[proposal.RejectLine], choice.Decision == "reject")
	}
	content := strings.Join(lines, "\n")
	if content == doc.Content {
		return doc, nil
	}
	message := fmt.Sprintf("review(deck): update %s (%d items)", path.Base(name), len(choices))
	if len(choices) == 1 {
		message = fmt.Sprintf("review(deck): %s %s #%d", choices[0].Decision, path.Base(name), choices[0].Index)
	}
	return e.write(ctx, name, content, expectedSHA, message)
}
