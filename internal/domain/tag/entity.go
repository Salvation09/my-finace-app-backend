package tag

import "my-finace-app-backend/internal/domain/shared"

type Tag struct {
	shared.BaseModel
	Name    string `gorm:"size:64;not null;uniqueIndex" json:"name"`
	Color   string `gorm:"size:32" json:"color"`
	Enabled bool   `gorm:"not null;default:true" json:"enabled"`
}

type TagLink struct {
	shared.BaseModel
	EntityType string `gorm:"size:32;not null;uniqueIndex:uk_tag_links_entity_tag" json:"entity_type"`
	EntityID   uint64 `gorm:"not null;uniqueIndex:uk_tag_links_entity_tag" json:"entity_id"`
	TagID      uint64 `gorm:"not null;index;uniqueIndex:uk_tag_links_entity_tag" json:"tag_id"`
}
