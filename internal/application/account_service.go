package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"my-finace-app-backend/internal/domain/account"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type AccountInput struct {
	OwnerID     uint64 `json:"owner_id"`
	ChannelID   uint64 `json:"channel_id"`
	Name        string `json:"name"`
	AccountType string `json:"account_type"`
	Currency    string `json:"currency"`
	Remark      string `json:"remark"`
}

type AccountView struct {
	ID               uint64 `json:"id"`
	OwnerID          uint64 `json:"owner_id"`
	OwnerName        string `json:"owner_name"`
	ChannelID        uint64 `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Name             string `json:"name"`
	AccountType      string `json:"account_type"`
	Currency         string `json:"currency"`
	Status           string `json:"status"`
	Remark           string `json:"remark"`
	UpdatedAt        string `json:"updated_at"`
	TotalMarketValue string `json:"total_market_value"`
	CashMarketValue  string `json:"cash_market_value"`
	CurrentYearPNL   string `json:"current_year_pnl"`
	HoldingCount     int64  `json:"holding_count"`
}

type AccountService struct {
	accounts repository.AccountRepository
	owners   repository.OwnerRepository
	channels repository.ChannelRepository
	assets   repository.AssetRepository
	holdings repository.HoldingRepository
	txRepo   repository.TransactionRepository
}

func NewAccountService(
	accounts repository.AccountRepository,
	owners repository.OwnerRepository,
	channels repository.ChannelRepository,
	assets repository.AssetRepository,
	holdings repository.HoldingRepository,
	txRepo ...repository.TransactionRepository,
) AccountService {
	service := AccountService{accounts: accounts, owners: owners, channels: channels, assets: assets, holdings: holdings}
	if len(txRepo) > 0 {
		service.txRepo = txRepo[0]
	}
	return service
}

func (s AccountService) List(ctx context.Context, filters repository.AccountFilters) (ListResult[AccountView], error) {
	items, err := s.accounts.List(ctx, filters)
	if err != nil {
		return ListResult[AccountView]{}, err
	}
	views := make([]AccountView, 0, len(items))
	for _, item := range items {
		view, err := s.buildView(ctx, item)
		if err != nil {
			return ListResult[AccountView]{}, err
		}
		views = append(views, view)
	}
	return listResult(views), nil
}

func (s AccountService) Get(ctx context.Context, id uint64) (AccountView, error) {
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return AccountView{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	return s.buildView(ctx, item)
}

func (s AccountService) Create(ctx context.Context, input AccountInput) (account.Account, error) {
	if err := s.validateOwnerChannel(ctx, input.OwnerID, input.ChannelID); err != nil {
		return account.Account{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || input.AccountType == "" {
		return account.Account{}, apierrors.New("ACCOUNT_INVALID", "账户名称和类型必填")
	}
	item := account.Account{
		OwnerID:     input.OwnerID,
		ChannelID:   input.ChannelID,
		Name:        name,
		AccountType: input.AccountType,
		Currency:    defaultString(input.Currency, "CNY"),
		Status:      "normal",
		Remark:      input.Remark,
	}
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Create(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_created", nil, item, input.Remark)
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func (s AccountService) Update(ctx context.Context, id uint64, input AccountInput) (account.Account, error) {
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return account.Account{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	before := item
	if err := s.validateOwnerChannel(ctx, input.OwnerID, input.ChannelID); err != nil {
		return account.Account{}, err
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || input.AccountType == "" {
		return account.Account{}, apierrors.New("ACCOUNT_INVALID", "账户名称和类型必填")
	}
	normalizedCurrency := defaultString(input.Currency, "CNY")
	item.OwnerID = input.OwnerID
	item.ChannelID = input.ChannelID
	item.Name = name
	item.AccountType = input.AccountType
	item.Currency = normalizedCurrency
	item.Remark = input.Remark
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_updated", before, item, input.Remark)
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func (s AccountService) SetStatus(ctx context.Context, id uint64, status string) (account.Account, error) {
	if err := validateAccountStatus(status); err != nil {
		return account.Account{}, err
	}
	item, err := s.accounts.Get(ctx, id)
	if err != nil {
		return account.Account{}, mapRepositoryError(err, "ACCOUNT_NOT_FOUND", "账户不存在")
	}
	before := item
	item.Status = status
	if err := s.accounts.Transaction(ctx, func(tx repository.AccountRepository) error {
		if err := tx.Save(ctx, &item); err != nil {
			return mapRepositoryError(err, "", "")
		}
		if before.Status != item.Status {
			return writeMasterDataAudit(ctx, tx, "account", item.ID, "account_status_changed", before, item, "")
		}
		return nil
	}); err != nil {
		return account.Account{}, err
	}
	return item, nil
}

func (s AccountService) validateOwnerChannel(ctx context.Context, ownerID uint64, channelID uint64) error {
	if _, err := s.owners.GetEnabled(ctx, ownerID); err != nil {
		return mapRepositoryError(err, "OWNER_NOT_FOUND", "归属人不存在或已停用")
	}
	if _, err := s.channels.GetEnabled(ctx, channelID); err != nil {
		return mapRepositoryError(err, "CHANNEL_NOT_FOUND", "渠道不存在或已停用")
	}
	return nil
}

func (s AccountService) buildView(ctx context.Context, item account.Account) (AccountView, error) {
	ownerItem, err := s.owners.Get(ctx, item.OwnerID)
	if err != nil {
		return AccountView{}, err
	}
	channelItem, err := s.channels.Get(ctx, item.ChannelID)
	if err != nil {
		return AccountView{}, err
	}
	holdings, err := s.holdings.ListActiveByAccount(ctx, item.ID)
	if err != nil {
		return AccountView{}, err
	}
	total := decimal.Zero
	cash := decimal.Zero
	for _, holdingItem := range holdings {
		value, _ := decimal.NewFromString(defaultString(holdingItem.MarketValue, "0"))
		total = total.Add(value)
		assetItem, err := s.assets.Get(ctx, holdingItem.AssetID)
		if err == nil && assetItem.AssetClass == "cash" {
			cash = cash.Add(value)
		}
	}
	currentYearPNL := decimal.Zero
	if !s.txRepo.IsZero() {
		year := time.Now().Year()
		transactions, err := s.txRepo.ListTransactions(ctx, repository.TransactionFilters{
			AccountID: fmt.Sprintf("%d", item.ID),
			Status:    "normal",
			DateFrom:  fmt.Sprintf("%04d-01-01", year),
			DateTo:    fmt.Sprintf("%04d-12-31", year),
		})
		if err != nil {
			return AccountView{}, err
		}
		currentYearPNL = buildAccountCurrentYearPNL(transactions, year)
	}
	return AccountView{
		ID: item.ID, OwnerID: item.OwnerID, OwnerName: ownerItem.Name, ChannelID: item.ChannelID,
		ChannelName: channelItem.Name, Name: item.Name, AccountType: item.AccountType, Currency: item.Currency,
		Status: item.Status, Remark: item.Remark, UpdatedAt: item.UpdatedAt.Format(time.RFC3339), TotalMarketValue: total.StringFixed(4),
		CashMarketValue: cash.StringFixed(4), CurrentYearPNL: currentYearPNL.StringFixed(4), HoldingCount: int64(len(holdings)),
	}, nil
}

func buildAccountCurrentYearPNL(transactions []txdomain.Transaction, year int) decimal.Decimal {
	yearPrefix := fmt.Sprintf("%04d-", year)
	total := decimal.Zero
	for _, item := range transactions {
		if item.Status == "voided" || !strings.HasPrefix(item.TxDate, yearPrefix) {
			continue
		}
		fee, _ := decimal.NewFromString(defaultString(item.Fee, "0"))
		switch item.TxType {
		case "sell":
			total = total.Add(optionalDecimal(item.RealizedPNL))
		case "dividend":
			if !isShareChangingDividendType(item.DividendType) {
				amount, _ := decimal.NewFromString(defaultString(item.Amount, "0"))
				total = total.Add(amount).Sub(fee)
			}
		case "interest":
			amount, _ := decimal.NewFromString(defaultString(item.Amount, "0"))
			total = total.Add(amount).Sub(fee)
		case "fee":
			amount, _ := decimal.NewFromString(defaultString(item.Amount, "0"))
			if amount.IsZero() {
				amount = fee
			}
			total = total.Sub(amount)
		}
	}
	return total
}
