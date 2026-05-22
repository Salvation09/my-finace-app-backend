package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/tag"

	"gorm.io/gorm"
)

type TagRepository struct {
	db *gorm.DB
}

func NewTagRepository(db *gorm.DB) TagRepository {
	return TagRepository{db: db}
}

func (r TagRepository) Transaction(ctx context.Context, fn func(tx TagRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(TagRepository{db: tx})
	})
}

func (r TagRepository) List(ctx context.Context) ([]tag.Tag, error) {
	var tags []tag.Tag
	err := r.db.WithContext(ctx).Order("id asc").Find(&tags).Error
	return tags, err
}

func (r TagRepository) Get(ctx context.Context, id uint64) (tag.Tag, error) {
	var item tag.Tag
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r TagRepository) Create(ctx context.Context, item *tag.Tag) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TagRepository) Save(ctx context.Context, item *tag.Tag) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r TagRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r TagRepository) ReplaceLinks(ctx context.Context, entityType string, entityID uint64, tagIDs []uint64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return replaceTagLinks(tx, entityType, entityID, tagIDs)
	})
}

func (r TagRepository) LoadViews(ctx context.Context, entityType string, entityID uint64) ([]TagView, error) {
	var links []tag.TagLink
	if err := r.db.WithContext(ctx).Where("entity_type = ? AND entity_id = ?", entityType, entityID).Find(&links).Error; err != nil {
		return nil, err
	}
	views := make([]TagView, 0, len(links))
	for _, link := range links {
		var item tag.Tag
		if err := r.db.WithContext(ctx).First(&item, link.TagID).Error; err != nil {
			return nil, err
		}
		views = append(views, TagView{ID: item.ID, Name: item.Name, Color: item.Color, Enabled: item.Enabled})
	}
	return views, nil
}

func replaceTagLinks(tx *gorm.DB, entityType string, entityID uint64, tagIDs []uint64) error {
	if err := tx.Where("entity_type = ? AND entity_id = ?", entityType, entityID).Delete(&tag.TagLink{}).Error; err != nil {
		return err
	}
	for _, tagID := range tagIDs {
		if tagID == 0 {
			continue
		}
		link := tag.TagLink{EntityType: entityType, EntityID: entityID, TagID: tagID}
		if err := tx.Create(&link).Error; err != nil {
			return err
		}
	}
	return nil
}

type TagView struct {
	ID      uint64 `json:"id"`
	Name    string `json:"name"`
	Color   string `json:"color"`
	Enabled bool   `json:"enabled"`
}
