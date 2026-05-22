package audit

import "my-finace-app-backend/internal/domain/shared"

type Log struct {
	shared.BaseModel
	EntityType string `gorm:"size:64;not null;index" json:"entity_type"`
	EntityID   uint64 `gorm:"not null;index" json:"entity_id"`
	Action     string `gorm:"size:64;not null;index" json:"action"`
	BeforeJSON string `gorm:"type:text" json:"before_json"`
	AfterJSON  string `gorm:"type:text" json:"after_json"`
	DiffJSON   string `gorm:"type:text" json:"diff_json"`
	Remark     string `gorm:"type:text" json:"remark"`
}

func (Log) TableName() string {
	return "audit_logs"
}
