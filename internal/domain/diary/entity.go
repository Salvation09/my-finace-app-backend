package diary

import (
	"time"

	"my-finace-app-backend/internal/domain/shared"
)

type Entry struct {
	shared.BaseModel
	Title           string     `gorm:"size:160;not null;index" json:"title"`
	EntryDate       string     `gorm:"type:date;not null;index" json:"entry_date"`
	PeriodType      string     `gorm:"size:32;not null;default:daily;index:idx_review_diary_period" json:"period_type"`
	PeriodKey       string     `gorm:"size:32;not null;index:idx_review_diary_period" json:"period_key"`
	TagsJSON        string     `gorm:"type:text" json:"tags_json"`
	ContentMarkdown string     `gorm:"type:longtext" json:"content_markdown"`
	ContentText     string     `gorm:"type:longtext" json:"content_text"`
	WordCount       int        `gorm:"not null;default:0" json:"word_count"`
	Status          string     `gorm:"size:32;not null;default:saved;index" json:"status"`
	DeletedAt       *time.Time `gorm:"index" json:"deleted_at,omitempty"`
}

func (Entry) TableName() string {
	return "review_diary_entries"
}

type Attachment struct {
	shared.BaseModel
	EntryID      *uint64 `gorm:"index" json:"entry_id"`
	FileName     string  `gorm:"size:255;not null" json:"file_name"`
	OriginalName string  `gorm:"size:255;not null" json:"original_name"`
	ContentType  string  `gorm:"size:128;not null" json:"content_type"`
	FileSize     int64   `gorm:"not null;default:0" json:"file_size"`
	StoragePath  string  `gorm:"type:text;not null" json:"storage_path"`
	PublicURL    string  `gorm:"type:text;not null" json:"public_url"`
	Status       string  `gorm:"size:32;not null;default:active;index" json:"status"`
}

func (Attachment) TableName() string {
	return "review_diary_attachments"
}
