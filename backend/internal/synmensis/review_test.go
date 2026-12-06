package synmensis

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const reviewPath = "inbox/2026-12-01_确认单.md"

func TestReviewFenceAwareDecisionsAreLossless(t *testing.T) {
	// Mirrors the Dec 1 confirmation format with anonymized content.
	ticks := strings.Repeat("\x60", 3)
	source := strings.Join([]string{
		"---", "date: 2026-12-01", "source: [daily/2026/12/2026-12-01_原语.md]", "status: pending", "---",
		"", "# 2026-12-01 确认单", "", "## 1. 建立场景", "  - [ ] 采纳  ", "- [X] 拒绝",
		"- 操作：新增", "- 目标：prompt/场景.md", "- 理由：保留说明", "- 来源：每日原语", "- 建议内容：",
		ticks + "\x60markdown", "## Scene", ticks + "yaml", "- [x] 采纳", "## Description", ticks,
		"## Description", "- [x] 拒绝", ticks + "\x60", "",
		"## 2. 修订另一个场景", "- [ ] 采纳", "- [ ] 拒绝", "- 建议内容：另一个补丁", "~~~diff",
		"## Scene", "- [x] 拒绝", "~~~", "",
		"## 提醒事项", "### 原语采集截断", "尾节保留  ", "",
	}, "\r\n")
	engine := testEngine(t, NewLocalStore(t.TempDir()))
	ctx := context.Background()
	doc, err := engine.WriteFile(ctx, reviewPath, source, "", "seed")
	if err != nil {
		t.Fatal(err)
	}
	review := ParseReview(reviewPath, doc.SHA, source)
	if review.TotalProposals != 2 || review.PendingCount != 1 || review.RejectedCount != 1 || review.Status != "pending" ||
		review.Date != "2026-12-01" || len(review.Source) != 1 || len(review.Appendices) != 1 ||
		review.Appendices[0].Heading != "提醒事项" || !strings.Contains(review.Proposals[0].SuggestionRaw, "## Description") ||
		review.Proposals[0].AcceptLine != 9 || review.Proposals[0].RejectLine != 10 {
		t.Fatalf("parsed review: %+v", review)
	}
	expected := source
	for _, tc := range []struct{ decision, accept, reject string }{
		{"accept", "x", " "}, {"reject", " ", "x"}, {"pending", " ", " "},
	} {
		next, err := engine.DecideReview(ctx, reviewPath, doc.SHA, []Decision{{1, tc.decision}})
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(expected, "\r\n")
		lines[9], lines[10] = "  - ["+tc.accept+"] 采纳  ", "- ["+tc.reject+"] 拒绝"
		expected = strings.Join(lines, "\r\n")
		if next.Content != expected {
			t.Fatalf("%s changed bytes outside the two checkbox markers", tc.decision)
		}
		doc = next
	}
	latest, err := engine.DecideReview(ctx, reviewPath, "stale", []Decision{{1, "accept"}})
	if !errors.Is(err, ErrConflict) || latest.SHA != doc.SHA {
		t.Fatalf("conflict = %v %v", latest, err)
	}
	summaries, err := engine.ListReviews(ctx)
	if err != nil || len(summaries) != 1 || summaries[0].PendingCount != 2 {
		t.Fatalf("summaries = %v, %v", summaries, err)
	}
}
