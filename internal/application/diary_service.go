package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"my-finace-app-backend/internal/domain/audit"
	diarydomain "my-finace-app-backend/internal/domain/diary"
	"my-finace-app-backend/internal/domain/shared"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"
)

const (
	diaryStatusSaved   = "saved"
	diaryStatusDeleted = "deleted"
)

type DiaryInput struct {
	Title           string   `json:"title"`
	EntryDate       string   `json:"entry_date"`
	PeriodType      string   `json:"period_type"`
	Tags            []string `json:"tags"`
	ContentMarkdown string   `json:"content_markdown"`
}

type DiaryListFilters struct {
	DateFrom   string
	DateTo     string
	Tag        string
	Keyword    string
	PeriodType string
	Limit      int
	Offset     int
}

type DiaryUploadConfig struct {
	UploadRoot    string
	PublicBaseURL string
	MaxBytes      int64
}

type DiaryAttachmentInput struct {
	EntryID      *uint64
	OriginalName string
	ContentType  string
	Size         int64
	Reader       io.Reader
}

type DiaryEntryView struct {
	ID              uint64                   `json:"id"`
	Title           string                   `json:"title"`
	EntryDate       string                   `json:"entry_date"`
	PeriodType      string                   `json:"period_type"`
	PeriodKey       string                   `json:"period_key"`
	Tags            []string                 `json:"tags"`
	ContentMarkdown string                   `json:"content_markdown"`
	ContentText     string                   `json:"content_text"`
	WordCount       int                      `json:"word_count"`
	Status          string                   `json:"status"`
	CreatedAt       time.Time                `json:"created_at"`
	UpdatedAt       time.Time                `json:"updated_at"`
	Attachments     []diarydomain.Attachment `json:"attachments,omitempty"`
}

type DiaryService struct {
	diaries repository.DiaryRepository
	uploads DiaryUploadConfig
}

type normalizedDiaryInput struct {
	Title           string
	EntryDate       string
	PeriodType      string
	PeriodKey       string
	Tags            []string
	TagsJSON        string
	ContentMarkdown string
	ContentText     string
	WordCount       int
}

func NewDiaryService(diaries repository.DiaryRepository, uploads DiaryUploadConfig) DiaryService {
	if strings.TrimSpace(uploads.UploadRoot) == "" {
		uploads.UploadRoot = "data/uploads/review-diaries"
	}
	if strings.TrimSpace(uploads.PublicBaseURL) == "" {
		uploads.PublicBaseURL = "/uploads/review-diaries"
	}
	if uploads.MaxBytes <= 0 {
		uploads.MaxBytes = 10 * 1024 * 1024
	}
	return DiaryService{diaries: diaries, uploads: uploads}
}

func (s DiaryService) List(ctx context.Context, filters DiaryListFilters) (ListResult[DiaryEntryView], error) {
	items, total, err := s.diaries.List(ctx, repository.DiaryListFilters{
		DateFrom: strings.TrimSpace(filters.DateFrom), DateTo: strings.TrimSpace(filters.DateTo),
		Tag: strings.TrimSpace(filters.Tag), Keyword: strings.TrimSpace(filters.Keyword),
		PeriodType: strings.TrimSpace(filters.PeriodType), Limit: filters.Limit, Offset: filters.Offset,
	})
	if err != nil {
		return ListResult[DiaryEntryView]{}, err
	}
	views := make([]DiaryEntryView, 0, len(items))
	for _, item := range items {
		views = append(views, diaryEntryView(item, nil))
	}
	return ListResult[DiaryEntryView]{Items: views, Total: total}, nil
}

func (s DiaryService) Get(ctx context.Context, id uint64) (DiaryEntryView, error) {
	item, err := s.diaries.Get(ctx, id)
	if err != nil {
		return DiaryEntryView{}, mapRepositoryError(err, "REVIEW_DIARY_NOT_FOUND", "复盘日记不存在")
	}
	attachments, err := s.diaries.ListAttachments(ctx, id)
	if err != nil {
		return DiaryEntryView{}, err
	}
	return diaryEntryView(item, attachments), nil
}

func (s DiaryService) Create(ctx context.Context, input DiaryInput) (DiaryEntryView, error) {
	normalized, err := normalizeDiaryInput(input)
	if err != nil {
		return DiaryEntryView{}, err
	}
	var result diarydomain.Entry
	err = s.diaries.Transaction(ctx, func(tx repository.DiaryRepository) error {
		item := diarydomain.Entry{
			Title: normalized.Title, EntryDate: normalized.EntryDate,
			PeriodType: normalized.PeriodType, PeriodKey: normalized.PeriodKey,
			TagsJSON: normalized.TagsJSON, ContentMarkdown: normalized.ContentMarkdown,
			ContentText: normalized.ContentText, WordCount: normalized.WordCount, Status: diaryStatusSaved,
		}
		if err := tx.Create(ctx, &item); err != nil {
			return err
		}
		if err := tx.BindOrphanAttachments(ctx, item.ID, extractMarkdownImageURLs(item.ContentMarkdown)); err != nil {
			return err
		}
		if err := writeDiaryAudit(ctx, tx, "review_diary", item.ID, "review_diary_created", nil, item, ""); err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return DiaryEntryView{}, err
	}
	attachments, err := s.diaries.ListAttachments(ctx, result.ID)
	if err != nil {
		return DiaryEntryView{}, err
	}
	return diaryEntryView(result, attachments), nil
}

func (s DiaryService) Update(ctx context.Context, id uint64, input DiaryInput) (DiaryEntryView, error) {
	normalized, err := normalizeDiaryInput(input)
	if err != nil {
		return DiaryEntryView{}, err
	}
	var result diarydomain.Entry
	err = s.diaries.Transaction(ctx, func(tx repository.DiaryRepository) error {
		item, err := tx.Get(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "REVIEW_DIARY_NOT_FOUND", "复盘日记不存在")
		}
		before := item
		item.Title = normalized.Title
		item.EntryDate = normalized.EntryDate
		item.PeriodType = normalized.PeriodType
		item.PeriodKey = normalized.PeriodKey
		item.TagsJSON = normalized.TagsJSON
		item.ContentMarkdown = normalized.ContentMarkdown
		item.ContentText = normalized.ContentText
		item.WordCount = normalized.WordCount
		item.Status = diaryStatusSaved
		if err := tx.Save(ctx, &item); err != nil {
			return err
		}
		if err := tx.BindOrphanAttachments(ctx, item.ID, extractMarkdownImageURLs(item.ContentMarkdown)); err != nil {
			return err
		}
		if err := writeDiaryAudit(ctx, tx, "review_diary", item.ID, "review_diary_updated", before, item, ""); err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return DiaryEntryView{}, err
	}
	attachments, err := s.diaries.ListAttachments(ctx, result.ID)
	if err != nil {
		return DiaryEntryView{}, err
	}
	return diaryEntryView(result, attachments), nil
}

func (s DiaryService) Delete(ctx context.Context, id uint64) (DiaryEntryView, error) {
	var result diarydomain.Entry
	now := time.Now()
	err := s.diaries.Transaction(ctx, func(tx repository.DiaryRepository) error {
		item, err := tx.Get(ctx, id)
		if err != nil {
			return mapRepositoryError(err, "REVIEW_DIARY_NOT_FOUND", "复盘日记不存在")
		}
		before := item
		item.Status = diaryStatusDeleted
		item.DeletedAt = &now
		if err := tx.Save(ctx, &item); err != nil {
			return err
		}
		if err := writeDiaryAudit(ctx, tx, "review_diary", item.ID, "review_diary_deleted", before, item, ""); err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return DiaryEntryView{}, err
	}
	return diaryEntryView(result, nil), nil
}

func (s DiaryService) UploadAttachment(ctx context.Context, input DiaryAttachmentInput) (diarydomain.Attachment, error) {
	if input.Reader == nil {
		return diarydomain.Attachment{}, apierrors.New("REVIEW_DIARY_ATTACHMENT_EMPTY", "图片文件不能为空")
	}
	if input.EntryID != nil {
		if _, err := s.diaries.Get(ctx, *input.EntryID); err != nil {
			return diarydomain.Attachment{}, mapRepositoryError(err, "REVIEW_DIARY_NOT_FOUND", "复盘日记不存在")
		}
	}
	contentType, ext, err := normalizeDiaryImageType(input.ContentType, input.OriginalName)
	if err != nil {
		return diarydomain.Attachment{}, err
	}
	if input.Size > s.uploads.MaxBytes {
		return diarydomain.Attachment{}, apierrors.New("REVIEW_DIARY_ATTACHMENT_TOO_LARGE", "图片不能超过 10MB")
	}
	now := time.Now()
	relDir := filepath.Join(now.Format("2006"), now.Format("01"))
	absDir := filepath.Join(s.uploads.UploadRoot, relDir)
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return diarydomain.Attachment{}, err
	}
	fileName, err := randomDiaryFileName(ext)
	if err != nil {
		return diarydomain.Attachment{}, err
	}
	relPath := filepath.ToSlash(filepath.Join(relDir, fileName))
	absPath := filepath.Join(absDir, fileName)
	out, err := os.Create(absPath)
	if err != nil {
		return diarydomain.Attachment{}, err
	}
	copied, copyErr := io.Copy(out, io.LimitReader(input.Reader, s.uploads.MaxBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(absPath)
		return diarydomain.Attachment{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(absPath)
		return diarydomain.Attachment{}, closeErr
	}
	if copied == 0 {
		_ = os.Remove(absPath)
		return diarydomain.Attachment{}, apierrors.New("REVIEW_DIARY_ATTACHMENT_EMPTY", "图片文件不能为空")
	}
	if copied > s.uploads.MaxBytes {
		_ = os.Remove(absPath)
		return diarydomain.Attachment{}, apierrors.New("REVIEW_DIARY_ATTACHMENT_TOO_LARGE", "图片不能超过 10MB")
	}
	publicURL := strings.TrimRight(s.uploads.PublicBaseURL, "/") + "/" + relPath
	attachment := diarydomain.Attachment{
		EntryID: input.EntryID, FileName: fileName, OriginalName: strings.TrimSpace(input.OriginalName),
		ContentType: contentType, FileSize: copied, StoragePath: filepath.ToSlash(absPath),
		PublicURL: publicURL, Status: "active",
	}
	if input.EntryID == nil {
		attachment.Status = "orphaned"
	}
	if err := s.diaries.SaveAttachment(ctx, &attachment); err != nil {
		_ = os.Remove(absPath)
		return diarydomain.Attachment{}, err
	}
	return attachment, nil
}

func normalizeDiaryInput(input DiaryInput) (normalizedDiaryInput, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return normalizedDiaryInput{}, apierrors.New("REVIEW_DIARY_TITLE_REQUIRED", "复盘日记标题必填")
	}
	if utf8.RuneCountInString(title) > 160 {
		return normalizedDiaryInput{}, apierrors.New("REVIEW_DIARY_TITLE_TOO_LONG", "复盘日记标题不能超过 160 个字符")
	}
	entryDate := shared.NormalizeDateString(input.EntryDate)
	parsedDate, err := time.Parse("2006-01-02", entryDate)
	if err != nil {
		return normalizedDiaryInput{}, apierrors.New("REVIEW_DIARY_DATE_INVALID", "复盘日记日期格式错误")
	}
	periodType := strings.TrimSpace(input.PeriodType)
	if periodType == "" {
		periodType = "daily"
	}
	if !slices.Contains([]string{"daily", "weekly", "custom"}, periodType) {
		return normalizedDiaryInput{}, apierrors.New("REVIEW_DIARY_PERIOD_INVALID", "复盘日记周期类型非法")
	}
	tags := normalizeDiaryTags(input.Tags)
	tagsJSONBytes, _ := json.Marshal(tags)
	contentText := markdownToPlainText(input.ContentMarkdown)
	return normalizedDiaryInput{
		Title: title, EntryDate: parsedDate.Format("2006-01-02"),
		PeriodType: periodType, PeriodKey: diaryPeriodKey(parsedDate, periodType),
		Tags: tags, TagsJSON: string(tagsJSONBytes), ContentMarkdown: input.ContentMarkdown,
		ContentText: contentText, WordCount: diaryWordCount(contentText),
	}, nil
}

func normalizeDiaryTags(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		tag := strings.TrimSpace(value)
		if tag == "" || seen[tag] {
			continue
		}
		if utf8.RuneCountInString(tag) > 32 {
			tag = string([]rune(tag)[:32])
		}
		seen[tag] = true
		result = append(result, tag)
		if len(result) >= 20 {
			break
		}
	}
	return result
}

func diaryPeriodKey(date time.Time, periodType string) string {
	switch periodType {
	case "weekly":
		year, week := date.ISOWeek()
		return formatDiaryWeek(year, week)
	case "custom":
		return date.Format("2006-01")
	default:
		return date.Format("2006-01-02")
	}
}

func formatDiaryWeek(year int, week int) string {
	return fmt.Sprintf("%04d-W%02d", year, week)
}

func markdownToPlainText(markdown string) string {
	text := markdown
	replacements := []struct {
		pattern string
		repl    string
	}{
		{`!\[([^\]]*)\]\([^)]+\)`, `$1`},
		{`\[([^\]]+)\]\([^)]+\)`, `$1`},
		{"`{3,}[^`]*`{3,}", " "},
		{"`([^`]*)`", "$1"},
		{`==([^=]+)==`, `$1`},
		{`[*_~#>\-|]+`, " "},
		{`[\[\]()]`, " "},
	}
	for _, replacement := range replacements {
		text = regexp.MustCompile(replacement.pattern).ReplaceAllString(text, replacement.repl)
	}
	return strings.Join(strings.Fields(text), " ")
}

func diaryWordCount(text string) int {
	return utf8.RuneCountInString(strings.ReplaceAll(text, " ", ""))
}

func parseDiaryTags(tagsJSON string) []string {
	var tags []string
	if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
		return []string{}
	}
	return tags
}

func diaryEntryView(item diarydomain.Entry, attachments []diarydomain.Attachment) DiaryEntryView {
	return DiaryEntryView{
		ID: item.ID, Title: item.Title, EntryDate: item.EntryDate,
		PeriodType: item.PeriodType, PeriodKey: item.PeriodKey, Tags: parseDiaryTags(item.TagsJSON),
		ContentMarkdown: item.ContentMarkdown, ContentText: item.ContentText,
		WordCount: item.WordCount, Status: item.Status,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, Attachments: attachments,
	}
}

func extractMarkdownImageURLs(markdown string) []string {
	matches := regexp.MustCompile(`!\[[^\]]*\]\(([^)]+)\)`).FindAllStringSubmatch(markdown, -1)
	urls := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) > 1 {
			urls = append(urls, strings.TrimSpace(match[1]))
		}
	}
	return urls
}

func normalizeDiaryImageType(contentType string, originalName string) (string, string, error) {
	contentType = strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	ext := strings.ToLower(filepath.Ext(originalName))
	allowed := map[string]string{
		"image/jpeg": ".jpg",
		"image/png":  ".png",
		"image/webp": ".webp",
		"image/gif":  ".gif",
	}
	if contentType == "" {
		switch ext {
		case ".jpg", ".jpeg":
			contentType = "image/jpeg"
		case ".png":
			contentType = "image/png"
		case ".webp":
			contentType = "image/webp"
		case ".gif":
			contentType = "image/gif"
		}
	}
	defaultExt, ok := allowed[contentType]
	if !ok {
		return "", "", apierrors.New("REVIEW_DIARY_ATTACHMENT_TYPE_INVALID", "仅支持 JPG、PNG、WebP 或 GIF 图片")
	}
	if ext == "" || (contentType == "image/jpeg" && ext == ".jpeg") {
		ext = defaultExt
	}
	return contentType, ext, nil
}

func randomDiaryFileName(ext string) (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes) + ext, nil
}

func writeDiaryAudit(ctx context.Context, tx repository.DiaryRepository, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	return tx.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType, EntityID: entityID, Action: action,
		BeforeJSON: marshalAuditJSON(before), AfterJSON: marshalAuditJSON(after), Remark: remark,
	})
}
