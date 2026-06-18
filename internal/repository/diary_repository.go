package repository

import (
	"context"
	"strings"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/diary"

	"gorm.io/gorm"
)

type DiaryListFilters struct {
	DateFrom   string
	DateTo     string
	Tag        string
	Keyword    string
	PeriodType string
	Limit      int
	Offset     int
}

type DiaryRepository struct {
	db *gorm.DB
}

func NewDiaryRepository(db *gorm.DB) DiaryRepository {
	return DiaryRepository{db: db}
}

func (r DiaryRepository) Transaction(ctx context.Context, fn func(tx DiaryRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(DiaryRepository{db: tx})
	})
}

func (r DiaryRepository) List(ctx context.Context, filters DiaryListFilters) ([]diary.Entry, int64, error) {
	var items []diary.Entry
	var total int64
	query := r.filteredEntries(ctx, filters)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := filters.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	err := query.Order("entry_date desc, updated_at desc, id desc").
		Limit(limit).
		Offset(max(filters.Offset, 0)).
		Find(&items).Error
	return items, total, err
}

func (r DiaryRepository) filteredEntries(ctx context.Context, filters DiaryListFilters) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&diary.Entry{}).Where("status <> ?", "deleted")
	if strings.TrimSpace(filters.DateFrom) != "" {
		query = query.Where("entry_date >= ?", strings.TrimSpace(filters.DateFrom))
	}
	if strings.TrimSpace(filters.DateTo) != "" {
		query = query.Where("entry_date <= ?", strings.TrimSpace(filters.DateTo))
	}
	if strings.TrimSpace(filters.PeriodType) != "" {
		query = query.Where("period_type = ?", strings.TrimSpace(filters.PeriodType))
	}
	if strings.TrimSpace(filters.Tag) != "" {
		like := "%" + strings.TrimSpace(filters.Tag) + "%"
		query = query.Where("tags_json LIKE ?", like)
	}
	if strings.TrimSpace(filters.Keyword) != "" {
		like := "%" + strings.TrimSpace(filters.Keyword) + "%"
		query = query.Where("(title LIKE ? OR content_text LIKE ?)", like, like)
	}
	return query
}

func (r DiaryRepository) Get(ctx context.Context, id uint64) (diary.Entry, error) {
	var item diary.Entry
	err := r.db.WithContext(ctx).Where("status <> ?", "deleted").First(&item, id).Error
	return item, err
}

func (r DiaryRepository) Create(ctx context.Context, item *diary.Entry) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r DiaryRepository) Save(ctx context.Context, item *diary.Entry) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DiaryRepository) ListAttachments(ctx context.Context, entryID uint64) ([]diary.Attachment, error) {
	var items []diary.Attachment
	err := r.db.WithContext(ctx).
		Where("entry_id = ? AND status <> ?", entryID, "deleted").
		Order("id asc").
		Find(&items).Error
	return items, err
}

func (r DiaryRepository) SaveAttachment(ctx context.Context, item *diary.Attachment) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r DiaryRepository) BindOrphanAttachments(ctx context.Context, entryID uint64, publicURLs []string) error {
	if len(publicURLs) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&diary.Attachment{}).
		Where("entry_id IS NULL AND public_url IN ?", publicURLs).
		Updates(map[string]any{"entry_id": entryID, "status": "active"}).Error
}

func (r DiaryRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
