package seed

import (
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/owner"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func Apply(db *gorm.DB) error {
	if err := seedOwners(db); err != nil {
		return err
	}
	return seedCashAsset(db)
}

func seedOwners(db *gorm.DB) error {
	owners := []owner.Owner{
		{Name: "我", Enabled: true},
		{Name: "爸爸", Enabled: true},
		{Name: "妈妈", Enabled: true},
	}

	for _, item := range owners {
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "name"}},
			DoNothing: true,
		}).Create(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func seedCashAsset(db *gorm.DB) error {
	code := "CASH"
	cash := asset.Asset{
		Name:       "现金/未投资余额",
		Code:       &code,
		AssetClass: "cash",
		SubType:    "system_cash",
		Market:     "system",
		Currency:   "CNY",
		Status:     "normal",
		Remark:     "系统现金持仓使用的全局现金标的",
	}

	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "market"}, {Name: "code"}},
		DoNothing: true,
	}).Create(&cash).Error
}
