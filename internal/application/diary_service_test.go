package application

import "testing"

func TestNormalizeDiaryInputForDailyEntry(t *testing.T) {
	got, err := normalizeDiaryInput(DiaryInput{
		Title:           "  周三复盘  ",
		EntryDate:       "2026-06-10T13:00:00+08:00",
		PeriodType:      "daily",
		Tags:            []string{" 情绪 ", "交易", "情绪", ""},
		ContentMarkdown: "# 复盘\n\n==观察== **风险**\n\n![图](http://example.test/a.png)",
	})
	if err != nil {
		t.Fatalf("normalize diary input: %v", err)
	}
	if got.Title != "周三复盘" {
		t.Fatalf("title = %q, want 周三复盘", got.Title)
	}
	if got.EntryDate != "2026-06-10" {
		t.Fatalf("entry date = %q, want 2026-06-10", got.EntryDate)
	}
	if got.PeriodType != "daily" || got.PeriodKey != "2026-06-10" {
		t.Fatalf("period = %s/%s, want daily/2026-06-10", got.PeriodType, got.PeriodKey)
	}
	if got.TagsJSON != `["情绪","交易"]` {
		t.Fatalf("tags json = %s, want deduped tags", got.TagsJSON)
	}
	if got.ContentText != "复盘 观察 风险 图" {
		t.Fatalf("content text = %q", got.ContentText)
	}
	if got.WordCount != 7 {
		t.Fatalf("word count = %d, want 7", got.WordCount)
	}
}

func TestNormalizeDiaryInputForWeeklyEntry(t *testing.T) {
	got, err := normalizeDiaryInput(DiaryInput{
		Title:           "周复盘",
		EntryDate:       "2026-06-10",
		PeriodType:      "weekly",
		ContentMarkdown: "本周保持纪律。",
	})
	if err != nil {
		t.Fatalf("normalize diary input: %v", err)
	}
	if got.PeriodKey != "2026-W24" {
		t.Fatalf("period key = %s, want 2026-W24", got.PeriodKey)
	}
}

func TestNormalizeDiaryInputRejectsEmptyTitle(t *testing.T) {
	_, err := normalizeDiaryInput(DiaryInput{
		Title:           " ",
		EntryDate:       "2026-06-10",
		ContentMarkdown: "复盘",
	})
	if err == nil {
		t.Fatalf("expected empty title to fail")
	}
}
