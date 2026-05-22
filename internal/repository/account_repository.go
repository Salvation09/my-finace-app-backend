package repository

import (
	"context"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/audit"

	"gorm.io/gorm"
)

type AccountFilters struct {
	OwnerID     string
	ChannelID   string
	AccountType string
	Status      string
}

type AccountRepository struct {
	db *gorm.DB
}

func NewAccountRepository(db *gorm.DB) AccountRepository {
	return AccountRepository{db: db}
}

func (r AccountRepository) Transaction(ctx context.Context, fn func(tx AccountRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(AccountRepository{db: tx})
	})
}

func (r AccountRepository) List(ctx context.Context, filters AccountFilters) ([]account.Account, error) {
	var accounts []account.Account
	query := r.db.WithContext(ctx).Model(&account.Account{})
	if filters.OwnerID != "" {
		query = query.Where("owner_id = ?", filters.OwnerID)
	}
	if filters.ChannelID != "" {
		query = query.Where("channel_id = ?", filters.ChannelID)
	}
	if filters.AccountType != "" {
		query = query.Where("account_type = ?", filters.AccountType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	err := query.Order("id asc").Find(&accounts).Error
	return accounts, err
}

func (r AccountRepository) Get(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).First(&item, id).Error
	return item, err
}

func (r AccountRepository) GetNormal(ctx context.Context, id uint64) (account.Account, error) {
	var item account.Account
	err := r.db.WithContext(ctx).Where("status = ?", "normal").First(&item, id).Error
	return item, err
}

func (r AccountRepository) Create(ctx context.Context, item *account.Account) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r AccountRepository) Save(ctx context.Context, item *account.Account) error {
	return r.db.WithContext(ctx).Save(item).Error
}

func (r AccountRepository) HasBusinessReferences(ctx context.Context, accountID uint64) (bool, error) {
	checks := []struct {
		table string
		where string
		args  []any
	}{
		{table: "setup_account_items", where: "account_id = ?", args: []any{accountID}},
		{table: "holdings", where: "account_id = ?", args: []any{accountID}},
		{table: "transactions", where: "account_id = ?", args: []any{accountID}},
		{table: "capital_flows", where: "from_account_id = ? OR to_account_id = ?", args: []any{accountID, accountID}},
		{table: "corrections", where: "account_id = ?", args: []any{accountID}},
		{table: "snapshot_accounts", where: "account_id = ?", args: []any{accountID}},
		{table: "snapshot_holdings", where: "account_id = ?", args: []any{accountID}},
		{table: "equity_ledger_entries", where: "related_account_id = ?", args: []any{accountID}},
	}
	for _, check := range checks {
		var count int64
		if err := r.db.WithContext(ctx).Table(check.table).Where(check.where, check.args...).Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (r AccountRepository) CreateAuditLog(ctx context.Context, item *audit.Log) error {
	return r.db.WithContext(ctx).Create(item).Error
}
