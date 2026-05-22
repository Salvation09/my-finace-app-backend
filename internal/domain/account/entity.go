package account

import "my-finace-app-backend/internal/domain/shared"

type Account struct {
	shared.BaseModel
	OwnerID     uint64 `gorm:"not null;index;uniqueIndex:uk_accounts_owner_channel_name" json:"owner_id"`
	ChannelID   uint64 `gorm:"not null;index;uniqueIndex:uk_accounts_owner_channel_name" json:"channel_id"`
	Name        string `gorm:"size:128;not null;uniqueIndex:uk_accounts_owner_channel_name" json:"name"`
	AccountType string `gorm:"size:32;not null" json:"account_type"`
	Currency    string `gorm:"size:16;not null;default:CNY" json:"currency"`
	Status      string `gorm:"size:32;not null;default:normal;index" json:"status"`
	Remark      string `gorm:"type:text" json:"remark"`
}
