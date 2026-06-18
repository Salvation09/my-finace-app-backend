package database

import (
	"fmt"
	"time"

	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/channel"
	"my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/dashboard"
	"my-finace-app-backend/internal/domain/diary"
	"my-finace-app-backend/internal/domain/equity"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/owner"
	"my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/setup"
	"my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/domain/tag"
	"my-finace-app-backend/internal/domain/transaction"
	"my-finace-app-backend/internal/domain/valuation"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	switch cfg.Driver {
	case "mysql":
		db, err := gorm.Open(mysql.Open(cfg.DSN), &gorm.Config{})
		if err != nil {
			return nil, err
		}
		if err := configureConnectionPool(db); err != nil {
			return nil, err
		}
		return db, nil
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.Driver)
	}
}

func configureConnectionPool(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)
	sqlDB.SetConnMaxLifetime(45 * time.Minute)
	return nil
}

func AutoMigrate(db *gorm.DB) error {
	if db.Migrator().HasIndex(&settlement.AnnualSettlement{}, "uk_annual_settlements_year_status") {
		if err := db.Migrator().DropIndex(&settlement.AnnualSettlement{}, "uk_annual_settlements_year_status"); err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(
		&owner.Owner{},
		&channel.Channel{},
		&account.Account{},
		&asset.Asset{},
		&tag.Tag{},
		&tag.TagLink{},
		&holding.Holding{},
		&setup.Batch{},
		&setup.AccountItem{},
		&transaction.Transaction{},
		&transaction.CapitalFlow{},
		&valuation.PriceQuote{},
		&valuation.QuoteSyncRun{},
		&valuation.QuoteSyncItem{},
		&correction.Correction{},
		&snapshot.Snapshot{},
		&snapshot.SnapshotAccount{},
		&snapshot.SnapshotHolding{},
		&snapshot.SnapshotTag{},
		&audit.Log{},
		&equity.LedgerEntry{},
		&settlement.Rule{},
		&settlement.AnnualSettlement{},
		&settlement.Adjustment{},
		&dashboard.TargetAllocation{},
		&dashboard.ReviewNote{},
		&dashboard.UserPreference{},
		&diary.Entry{},
		&diary.Attachment{},
	); err != nil {
		return err
	}
	return backfillAnnualSettlementActiveKeys(db)
}

func backfillAnnualSettlementActiveKeys(db *gorm.DB) error {
	if err := db.Exec(`
		UPDATE annual_settlements
		SET active_key = CONCAT(year, ':', status)
		WHERE status IN ('trial', 'confirmed', 'adjusted') AND active_key IS NULL
	`).Error; err != nil {
		return err
	}
	return db.Exec(`
		UPDATE annual_settlements
		SET active_key = NULL
		WHERE status NOT IN ('trial', 'confirmed', 'adjusted') AND active_key IS NOT NULL
	`).Error
}
