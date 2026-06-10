package application

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	auditdomain "my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/channel"
	correctiondomain "my-finace-app-backend/internal/domain/correction"
	dashboarddomain "my-finace-app-backend/internal/domain/dashboard"
	"my-finace-app-backend/internal/domain/equity"
	"my-finace-app-backend/internal/domain/holding"
	"my-finace-app-backend/internal/domain/owner"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/setup"
	"my-finace-app-backend/internal/domain/snapshot"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	"my-finace-app-backend/internal/infrastructure/database"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestAccountCorrectionAnchorIgnoresNonCashAdjustmentTypes(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	repo := repository.NewTransactionRepository(db)

	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-31",
		AdjustmentType: "error_fix", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed non-cash account correction: %v", err)
	}

	anchored, err := repo.HasEffectiveAccountCorrectionAfterTransaction(ctx, scope.Account.ID, "2026-01-01", 1)
	if err != nil {
		t.Fatalf("check account correction anchor: %v", err)
	}
	if anchored {
		t.Fatalf("error_fix account correction should not anchor cash reversal")
	}

	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
		AdjustmentType: "cash_balance", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed cash account correction: %v", err)
	}
	anchored, err = repo.HasEffectiveAccountCorrectionAfterTransaction(ctx, scope.Account.ID, "2026-01-01", 1)
	if err != nil {
		t.Fatalf("check cash account correction anchor: %v", err)
	}
	if !anchored {
		t.Fatalf("cash_balance account correction should anchor cash reversal")
	}
}

func TestAccountCorrectionNegativeUnappliedDifferenceRequiresReason(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed stock holding: %v", err)
	}
	correctedTotal := "900.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-03-31",
			Source: "manual", CorrectedTotalAssets: &correctedTotal, AdjustmentType: "error_fix",
		})

	if err == nil {
		t.Fatalf("negative account difference without reason should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "ACCOUNT_ADJUSTMENT_REASON_REQUIRED" {
		t.Fatalf("error = %v, want ACCOUNT_ADJUSTMENT_REASON_REQUIRED", err)
	}
}

func TestVoidTransactionIgnoresLaterNonCashAccountCorrectionWhenRebuildingCash(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	setupItem.CashBalance = "1000.0000"
	if err := db.Save(&setupItem).Error; err != nil {
		t.Fatalf("seed setup cash anchor: %v", err)
	}
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	stock := seedStockAsset(t, db)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	result, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-02",
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		Quantity: stringPtr("1.00000000"), Reason: "duplicated buy",
	})
	if err != nil {
		t.Fatalf("create buy: %v", err)
	}
	nonCashState := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "900.0000", CalculatedTotalAssets: "900.0000"}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-10",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, nonCashState), AfterJSON: mustAccountStateJSON(t, nonCashState),
		DiffJSON: "{}", Status: "effective", AdjustmentType: "error_fix",
	}).Error; err != nil {
		t.Fatalf("seed non-cash account correction: %v", err)
	}

	if _, err := service.VoidTransaction(ctx, result.TransactionID, VoidInput{VoidReason: "remove duplicate"}); err != nil {
		t.Fatalf("void transaction: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash: %v", err)
	}
	if cash.MarketValue != "1000.0000" {
		t.Fatalf("cash market value = %s, want 1000.0000 because non-cash correction must not anchor rebuild", cash.MarketValue)
	}
}

func TestVoidCapitalFlowRejectsFlowGeneratedByEffectiveCorrection(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	fromAccountID := scope.Account.ID
	flow := txdomain.CapitalFlow{
		FlowType: "external_out", OwnershipType: "family_trust", FromAccountID: &fromAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-03-01",
		ReasonType: "consume", Status: "normal",
	}
	if err := db.Create(&flow).Error; err != nil {
		t.Fatalf("seed generated capital flow: %v", err)
	}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-03-01",
		AdjustmentType: "consume", GeneratedCapitalFlowID: &flow.ID, Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed linked correction: %v", err)
	}

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		VoidCapitalFlow(ctx, flow.ID, VoidInput{VoidReason: "try direct void"})

	if err == nil {
		t.Fatalf("direct void of a capital flow generated by an effective correction should fail")
	}
	var reloaded txdomain.CapitalFlow
	if err := db.First(&reloaded, flow.ID).Error; err != nil {
		t.Fatalf("reload capital flow: %v", err)
	}
	if reloaded.Status != "normal" {
		t.Fatalf("flow status = %s, want normal after rejected direct void", reloaded.Status)
	}
}

func TestVoidCapitalFlowBeforeAccountCorrectionPreservesCorrectedCash(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1200.0000")
	toAccountID := scope.Account.ID
	flow := txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-01-01",
		Status: "normal",
	}
	if err := db.Create(&flow).Error; err != nil {
		t.Fatalf("seed capital flow: %v", err)
	}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
		AdjustmentType: "cash_balance", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed later account correction: %v", err)
	}

	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		VoidCapitalFlow(ctx, flow.ID, VoidInput{VoidReason: "duplicate input"}); err != nil {
		t.Fatalf("void capital flow: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("load cash holding: %v", err)
	}
	if cash.MarketValue != "1200.0000" {
		t.Fatalf("cash after void capital flow = %s, want later account correction preserved at 1200.0000", cash.MarketValue)
	}
}

func TestCreateCapitalFlowBeforeAccountCorrectionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1200.0000")
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-03-01",
		AdjustmentType: "cash_balance", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed later account correction: %v", err)
	}

	toAccountID := scope.Account.ID
	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateCapitalFlow(ctx, CapitalFlowInput{
			FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-02-01",
		})

	if err == nil {
		t.Fatalf("creating a capital flow before a later account correction should fail")
	}
	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("load cash holding: %v", err)
	}
	if cash.MarketValue != "1200.0000" {
		t.Fatalf("cash after rejected capital flow = %s, want corrected cash preserved at 1200.0000", cash.MarketValue)
	}
}

func TestCreateTransactionBeforeHoldingCorrectionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	quantity := "10.00000000"
	cost := "1000.0000"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-03-01", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed later holding correction: %v", err)
	}

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-02-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Reason: "补录历史买入",
		})

	if err == nil {
		t.Fatalf("creating a transaction before a later holding correction should fail")
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("holding market value after rejected transaction = %s, want corrected value preserved at 1000.0000", reloaded.MarketValue)
	}
}

func TestCreateTransactionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-02-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Reason: "补录已确认年份买入",
		})

	if err == nil {
		t.Fatalf("creating a transaction in a confirmed settlement year should fail")
	}
	var count int64
	if err := db.Model(&txdomain.Transaction{}).Where("account_id = ?", scope.Account.ID).Count(&count).Error; err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if count != 0 {
		t.Fatalf("transaction count = %d, want 0 after rejected create", count)
	}
}

func TestVoidTransactionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	quantity := "1.00000000"
	cost := "100.0000"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "100.0000", Status: "holding", Source: "transaction",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	txItem := txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: stock.ID, HoldingID: &current.ID, TxType: "buy",
		TxDate: "2026-02-01", Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		Reason: "已确认年份买入", ReviewStatus: "pending", Status: "normal",
	}
	if err := db.Create(&txItem).Error; err != nil {
		t.Fatalf("seed transaction: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		VoidTransaction(ctx, txItem.ID, VoidInput{VoidReason: "已确认年份修正"})

	if err == nil {
		t.Fatalf("voiding a transaction in a confirmed settlement year should fail")
	}
	var reloaded txdomain.Transaction
	if err := db.First(&reloaded, txItem.ID).Error; err != nil {
		t.Fatalf("reload transaction: %v", err)
	}
	if reloaded.Status != "normal" {
		t.Fatalf("transaction status = %s, want normal after rejected void", reloaded.Status)
	}
}

func TestCreateCapitalFlowInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	toAccountID := scope.Account.ID
	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateCapitalFlow(ctx, CapitalFlowInput{
			FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-02-01",
		})

	if err == nil {
		t.Fatalf("creating a capital flow in a confirmed settlement year should fail")
	}
	var count int64
	if err := db.Model(&txdomain.CapitalFlow{}).Where("to_account_id = ?", scope.Account.ID).Count(&count).Error; err != nil {
		t.Fatalf("count capital flows: %v", err)
	}
	if count != 0 {
		t.Fatalf("capital flow count = %d, want 0 after rejected create", count)
	}
}

func TestVoidCapitalFlowInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	toAccountID := scope.Account.ID
	flow := txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-02-01", Status: "normal",
	}
	if err := db.Create(&flow).Error; err != nil {
		t.Fatalf("seed capital flow: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		VoidCapitalFlow(ctx, flow.ID, VoidInput{VoidReason: "已确认年份修正"})

	if err == nil {
		t.Fatalf("voiding a capital flow in a confirmed settlement year should fail")
	}
	var reloaded txdomain.CapitalFlow
	if err := db.First(&reloaded, flow.ID).Error; err != nil {
		t.Fatalf("reload capital flow: %v", err)
	}
	if reloaded.Status != "normal" {
		t.Fatalf("capital flow status = %s, want normal after rejected void", reloaded.Status)
	}
}

func TestCreateHoldingCorrectionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")
	correctedValue := "1200.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
			CorrectionDate: "2026-02-01", Source: "manual", CorrectedMarketValue: &correctedValue,
		})

	if err == nil {
		t.Fatalf("creating a holding correction in a confirmed settlement year should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_YEAR_LOCKED" {
		t.Fatalf("error = %v, want SETTLEMENT_YEAR_LOCKED", err)
	}
	var count int64
	if err := db.Model(&correctiondomain.Correction{}).Where("account_id = ?", scope.Account.ID).Count(&count).Error; err != nil {
		t.Fatalf("count corrections: %v", err)
	}
	if count != 0 {
		t.Fatalf("correction count = %d, want 0 after rejected create", count)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("holding market value = %s, want original value after rejected correction", reloaded.MarketValue)
	}
}

func TestCreateCashBalanceCorrectionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")
	correctedTotal := "1200.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
			Source: "manual", CorrectedTotalAssets: &correctedTotal, AdjustmentType: "cash_balance",
		})

	if err == nil {
		t.Fatalf("creating a cash balance correction in a confirmed settlement year should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_YEAR_LOCKED" {
		t.Fatalf("error = %v, want SETTLEMENT_YEAR_LOCKED", err)
	}
	var count int64
	if err := db.Model(&correctiondomain.Correction{}).Where("account_id = ?", scope.Account.ID).Count(&count).Error; err != nil {
		t.Fatalf("count corrections: %v", err)
	}
	if count != 0 {
		t.Fatalf("correction count = %d, want 0 after rejected create", count)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, "account_id = ? AND asset_id = ?", scope.Account.ID, scope.CashAsset.ID).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("cash market value = %s, want original value after rejected correction", reloaded.MarketValue)
	}
}

func TestVoidHoldingCorrectionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1200.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	before := current
	before.MarketValue = "1000.0000"
	item := correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-02-01", Source: "manual", BeforeJSON: mustHoldingJSON(t, before),
		AfterJSON: mustHoldingJSON(t, current), Status: "effective",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding correction: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, item.ID, VoidInput{VoidReason: "已确认年份修正"})

	if err == nil {
		t.Fatalf("voiding a holding correction in a confirmed settlement year should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_YEAR_LOCKED" {
		t.Fatalf("error = %v, want SETTLEMENT_YEAR_LOCKED", err)
	}
	var reloadedCorrection correctiondomain.Correction
	if err := db.First(&reloadedCorrection, item.ID).Error; err != nil {
		t.Fatalf("reload correction: %v", err)
	}
	if reloadedCorrection.Status != "effective" {
		t.Fatalf("correction status = %s, want effective after rejected void", reloadedCorrection.Status)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1200.0000" {
		t.Fatalf("holding market value = %s, want unchanged after rejected void", reloaded.MarketValue)
	}
}

func TestVoidCashBalanceCorrectionInConfirmedSettlementYearIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	cash := seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1200.0000")
	before := accountCorrectionState{AccountID: scope.Account.ID, CashHoldingID: &cash.ID, CashBalance: "1000.0000", CalculatedTotalAssets: "1000.0000"}
	after := accountCorrectionState{AccountID: scope.Account.ID, CashHoldingID: &cash.ID, CashBalance: "1200.0000", CalculatedTotalAssets: "1200.0000"}
	item := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
		AdjustmentType: "cash_balance", Source: "manual", BeforeJSON: mustAccountStateJSON(t, before),
		AfterJSON: mustAccountStateJSON(t, after), Status: "effective",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed cash correction: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, item.ID, VoidInput{VoidReason: "已确认年份修正"})

	if err == nil {
		t.Fatalf("voiding a cash balance correction in a confirmed settlement year should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_YEAR_LOCKED" {
		t.Fatalf("error = %v, want SETTLEMENT_YEAR_LOCKED", err)
	}
	var reloadedCorrection correctiondomain.Correction
	if err := db.First(&reloadedCorrection, item.ID).Error; err != nil {
		t.Fatalf("reload correction: %v", err)
	}
	if reloadedCorrection.Status != "effective" {
		t.Fatalf("correction status = %s, want effective after rejected void", reloadedCorrection.Status)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, cash.ID).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if reloaded.MarketValue != "1200.0000" {
		t.Fatalf("cash market value = %s, want unchanged after rejected void", reloaded.MarketValue)
	}
}

func TestConfirmedSetupMutationIsBlockedAfterFinalSettlement(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, item := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	cost := "900.0000"
	initialHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", CostAmount: &cost, Status: "holding", Source: "setup_initial", SourceRefID: &item.ID,
	}
	if err := db.Create(&initialHolding).Error; err != nil {
		t.Fatalf("seed setup holding: %v", err)
	}
	if err := db.Create(&settlementdomain.AnnualSettlement{
		Year: batch.StartYear, Status: "confirmed", BaseReturnRate: "0.04000000", ShareRatio: "0.60000000",
		EndingSnapshotID: 1, BeginningTotalAssets: "1000.0000", EndingTotalAssets: "1100.0000",
		WeightedPrincipal: "1000.0000", AnnualProfit: "100.0000", MyWeightedPrincipal: "100.0000",
		MyInvestmentProfit: "10.0000", FamilyWeightedPrincipal: "900.0000", FamilyProfit: "90.0000",
		FamilyBaseProfit: "36.0000", ExcessProfit: "54.0000", MyManagementShare: "32.4000",
		DistanceToThreshold: "0.0000",
	}).Error; err != nil {
		t.Fatalf("seed confirmed settlement: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).UpdateInitialHolding(ctx, initialHolding.ID, SetupHoldingInput{
		MarketValue: "1200.0000",
	})

	if err == nil {
		t.Fatalf("confirmed setup mutation should be blocked after final annual settlement exists")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_CONFIRMED_SETTLEMENT_EXISTS" {
		t.Fatalf("error = %v, want SETUP_CONFIRMED_SETTLEMENT_EXISTS", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, initialHolding.ID).Error; err != nil {
		t.Fatalf("reload setup holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("holding market value = %s, want original value after rejected setup mutation", reloaded.MarketValue)
	}
}

func TestConfirmedSetupAccountItemCanBeUpdatedBeforeFinalSettlement(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)

	view, err := NewSetupService(repository.NewSetupRepository(db)).UpdateAccountItem(ctx, item.ID, SetupAccountInput{
		CurrentTotalAssets: "1500.0000",
		YTDProfit:          "100.0000",
		YTDExternalIn:      "50.0000",
		YTDExternalOut:     "20.0000",
		ConsumeAmount:      "30.0000",
		Remark:             "confirmed setup correction",
	})

	if err != nil {
		t.Fatalf("confirmed setup account item update before final settlement should pass: %v", err)
	}
	if view.CurrentTotalAssets != "1500.0000" {
		t.Fatalf("current total assets = %s, want 1500.0000", view.CurrentTotalAssets)
	}
}

func TestConfirmedSetupCanBeReconfirmedBeforeFinalSettlement(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: batch.SetupDate, EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}

	result, err := NewSetupService(repository.NewSetupRepository(db)).Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "200.0000",
		ConfirmRemark:   "reconfirm after setup correction",
	})

	if err != nil {
		t.Fatalf("confirmed setup reconfirm before final settlement should pass: %v", err)
	}
	if result.Status != "confirmed" {
		t.Fatalf("reconfirmed batch status = %s, want confirmed", result.Status)
	}
	var entry equity.LedgerEntry
	if err := db.Where("source = ? AND source_ref_id = ? AND entry_type = ?", "setup_confirm", batch.ID, "initial").
		First(&entry).Error; err != nil {
		t.Fatalf("reload initial equity entry: %v", err)
	}
	if entry.Amount != "200.0000" || entry.Remark != "reconfirm after setup correction" {
		t.Fatalf("initial equity entry = amount %s remark %q, want updated reconfirm values", entry.Amount, entry.Remark)
	}
}

func TestConfirmedSetupReconfirmValidatesSubmittedInitialEquity(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: batch.SetupDate, EntryType: "initial", Amount: "1200.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed stale initial equity entry: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "800.0000",
		ConfirmRemark:   "fix stale initial equity",
	})

	if err != nil {
		t.Fatalf("reconfirm should validate the submitted initial equity instead of stale report value: %v", err)
	}
}

func TestSetupYTDExternalFlowsAreIncludedInSettlementProfit(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	confirmedAt := time.Now()
	batch := setup.Batch{Name: "mid-year setup", StartYear: 2026, SetupDate: "2026-06-30", Status: "confirmed", ConfirmedAt: &confirmedAt}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	item := setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: scope.Account.ID, CurrentTotalAssets: "100.0000",
		YTDProfit: "10.0000", YTDExternalIn: "20.0000", YTDExternalOut: "5.0000",
		ConsumeAmount: "1.0000", EffectiveExternalOut: "6.0000", HoldingMarketValueSum: "100.0000",
		CashBalance: "0.0000", EstimatedBeginningPrincipal: "76.0000", Status: "active",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}
	seedConfirmedSnapshot(t, db, "2026-12-31", "year_end", "100.0000")

	trial, err := NewSettlementService(repository.NewSettlementRepository(db)).Trial(ctx, 2026)
	if err != nil {
		t.Fatalf("calculate settlement trial: %v", err)
	}
	if trial.ExternalInSum != "20.0000" {
		t.Fatalf("external in sum = %s, want setup YTD external in 20.0000", trial.ExternalInSum)
	}
	if trial.ExternalOutSum != "6.0000" {
		t.Fatalf("external out sum = %s, want setup YTD external out plus consume 6.0000", trial.ExternalOutSum)
	}
	if trial.AnnualProfit != "10.0000" {
		t.Fatalf("annual profit = %s, want setup YTD profit 10.0000", trial.AnnualProfit)
	}
	if trial.WeightedPrincipal != "90.0000" {
		t.Fatalf("weighted principal = %s, want setup YTD flows weighted from year start", trial.WeightedPrincipal)
	}
	monthlyIn, err := repository.NewDashboardRepository(db).SumCapitalFlows(ctx, "2026-07-01", "2026-07-31", "external_in")
	if err != nil {
		t.Fatalf("sum monthly external in: %v", err)
	}
	if monthlyIn != "0.0000" {
		t.Fatalf("monthly external in after setup = %s, want setup YTD flow excluded from non-YTD period", monthlyIn)
	}
}

func TestSetupConfirmRejectsUnboundManualHoldingsOnSetupAccounts(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch := setup.Batch{Name: "initial", StartYear: 2026, SetupDate: "2026-06-30", Status: "draft"}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	item := setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: scope.Account.ID, CurrentTotalAssets: "1000.0000",
		YTDProfit: "0.0000", YTDExternalIn: "0.0000", YTDExternalOut: "0.0000",
		ConsumeAmount: "0.0000", EffectiveExternalOut: "0.0000", HoldingMarketValueSum: "0.0000",
		CashBalance: "1000.0000", EstimatedBeginningPrincipal: "1000.0000", Status: "active",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed unbound manual holding: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "0.0000",
		ConfirmRemark:   "confirm with detached holding",
	})

	if err == nil {
		t.Fatalf("setup confirm should reject active manual holdings not linked to setup account items")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_UNBOUND_HOLDINGS_EXIST" {
		t.Fatalf("error = %v, want SETUP_UNBOUND_HOLDINGS_EXIST", err)
	}
}

func TestBuyingAfterRemovedSetupHoldingCreatesFreshHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	setupService := NewSetupService(repository.NewSetupRepository(db))
	created, err := setupService.CreateInitialHolding(ctx, setupItem.ID, SetupHoldingInput{
		AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: stringPtr("10.00000000"), MarketValue: "500.0000", CostAmount: stringPtr("400.0000"),
	})
	if err != nil {
		t.Fatalf("create setup holding: %v", err)
	}
	removedID := created.HoldingID
	if _, err := setupService.RemoveInitialHolding(ctx, removedID); err != nil {
		t.Fatalf("remove setup holding: %v", err)
	}

	buyResult, err := NewTransactionService(repository.NewTransactionRepository(db)).CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-02-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		Quantity: stringPtr("1.00000000"), Reason: "buy after removed setup holding",
	})

	if err != nil {
		t.Fatalf("create buy after removed setup holding: %v", err)
	}
	if buyResult.HoldingID == nil {
		t.Fatalf("buy holding id is nil, want fresh holding")
	}
	if *buyResult.HoldingID == removedID {
		t.Fatalf("buy reused archived setup holding %d, want a fresh holding", removedID)
	}
	if buyResult.Holding == nil {
		t.Fatalf("buy result holding is nil")
	}
	if buyResult.Holding.MarketValue != "100.0000" {
		t.Fatalf("fresh holding market value = %s, want 100.0000", buyResult.Holding.MarketValue)
	}
	if buyResult.Holding.CostAmount == nil || *buyResult.Holding.CostAmount != "100.0000" {
		t.Fatalf("fresh holding cost = %v, want 100.0000", buyResult.Holding.CostAmount)
	}
	var removed holding.Holding
	if err := db.First(&removed, removedID).Error; err != nil {
		t.Fatalf("reload removed holding: %v", err)
	}
	if removed.Status != "archived" {
		t.Fatalf("removed setup holding status = %s, want archived", removed.Status)
	}
}

func TestHistoricalSnapshotIgnoresRemovedSetupHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	setupService := NewSetupService(repository.NewSetupRepository(db))
	created, err := setupService.CreateInitialHolding(ctx, setupItem.ID, SetupHoldingInput{
		AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: stringPtr("10.00000000"), MarketValue: "500.0000", CostAmount: stringPtr("400.0000"),
	})
	if err != nil {
		t.Fatalf("create setup holding: %v", err)
	}
	if _, err := setupService.RemoveInitialHolding(ctx, created.HoldingID); err != nil {
		t.Fatalf("remove setup holding: %v", err)
	}
	toAccountID := scope.Account.ID
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", FlowDate: "2026-03-01", ReasonType: "invest_in",
	}); err != nil {
		t.Fatalf("create later capital flow: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{
		SnapshotDate: "2026-01-31", SnapshotType: "month_end",
	})
	if err != nil {
		t.Fatalf("generate historical snapshot: %v", err)
	}

	detail, err := snapshotService.Get(ctx, result.SnapshotID)
	if err != nil {
		t.Fatalf("get historical snapshot: %v", err)
	}
	if detail.Snapshot.TotalAssets != "1000.0000" {
		t.Fatalf("historical total assets = %s, want 1000.0000 without removed setup holding", detail.Snapshot.TotalAssets)
	}
	for _, snapshotHolding := range detail.Holdings {
		if snapshotHolding.AssetID == stock.ID {
			t.Fatalf("historical snapshot includes removed setup holding asset %d", stock.ID)
		}
	}
}

func TestVoidSettlementReversesEquityEntriesAndUnlocksYearEndSnapshotRebuild(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	confirmedAt := time.Now()
	yearEnd := snapshot.Snapshot{
		SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1100.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "1000.0000",
	}
	if err := db.Create(&yearEnd).Error; err != nil {
		t.Fatalf("seed year-end snapshot: %v", err)
	}
	settlement := settlementdomain.AnnualSettlement{
		Year: 2026, Status: "confirmed", BaseReturnRate: "0.04000000", ShareRatio: "0.60000000",
		EndingSnapshotID: yearEnd.ID, BeginningTotalAssets: "1000.0000", EndingTotalAssets: "1100.0000",
		WeightedPrincipal: "1000.0000", AnnualProfit: "100.0000", MyWeightedPrincipal: "100.0000",
		MyInvestmentProfit: "10.0000", FamilyWeightedPrincipal: "900.0000", FamilyProfit: "90.0000",
		FamilyBaseProfit: "36.0000", ExcessProfit: "54.0000", MyManagementShare: "32.4000",
		DistanceToThreshold: "0.0000", ConfirmedAt: &confirmedAt,
	}
	if err := db.Create(&settlement).Error; err != nil {
		t.Fatalf("seed confirmed settlement: %v", err)
	}
	for _, entry := range []equity.LedgerEntry{
		{EntryDate: "2026-12-31", EntryType: "investment_profit", Amount: "10.0000", SettlementID: &settlement.ID, Status: "effective", Source: "annual_settlement_investment_profit", SourceRefID: &settlement.ID},
		{EntryDate: "2026-12-31", EntryType: "management_share", Amount: "32.4000", SettlementID: &settlement.ID, Status: "effective", Source: "annual_settlement_management_share", SourceRefID: &settlement.ID},
	} {
		if err := db.Create(&entry).Error; err != nil {
			t.Fatalf("seed equity entry: %v", err)
		}
	}

	voided, err := NewSettlementService(repository.NewSettlementRepository(db)).
		Void(ctx, 2026, VoidInput{VoidReason: "correct year-end snapshot"})
	if err != nil {
		t.Fatalf("void settlement: %v", err)
	}
	if voided.Status != "voided" {
		t.Fatalf("settlement status = %s, want voided", voided.Status)
	}
	var reversalCount int64
	if err := db.Model(&equity.LedgerEntry{}).
		Where("settlement_id = ? AND entry_type = ? AND status = ?", settlement.ID, "reversal", "effective").
		Count(&reversalCount).Error; err != nil {
		t.Fatalf("count reversal entries: %v", err)
	}
	if reversalCount != 2 {
		t.Fatalf("reversal entry count = %d, want 2", reversalCount)
	}
}

func TestVoidSettlementCanRepeatAfterReconfirmation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	yearEnd := snapshot.Snapshot{
		SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1100.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "1000.0000",
	}
	if err := db.Create(&yearEnd).Error; err != nil {
		t.Fatalf("seed year-end snapshot: %v", err)
	}
	first := seedConfirmedSettlementWithEquityEntries(t, db, 2026, yearEnd.ID, "10.0000", "32.4000")
	service := NewSettlementService(repository.NewSettlementRepository(db))
	if _, err := service.Void(ctx, 2026, VoidInput{VoidReason: "first void"}); err != nil {
		t.Fatalf("first void settlement: %v", err)
	}
	second := seedConfirmedSettlementWithEquityEntries(t, db, 2026, yearEnd.ID, "12.0000", "36.0000")

	voided, err := service.Void(ctx, 2026, VoidInput{VoidReason: "second void"})

	if err != nil {
		t.Fatalf("second void after reconfirmation should pass: %v", err)
	}
	if voided.ID != second.ID || voided.Status != "voided" {
		t.Fatalf("voided settlement = %+v, want id %d status voided", voided, second.ID)
	}
	var voidedCount int64
	if err := db.Model(&settlementdomain.AnnualSettlement{}).
		Where("year = ? AND status = ?", 2026, "voided").Count(&voidedCount).Error; err != nil {
		t.Fatalf("count voided settlements: %v", err)
	}
	if voidedCount != 2 {
		t.Fatalf("voided settlement count = %d, want 2; first id was %d", voidedCount, first.ID)
	}
}

func TestVoidAccountCorrectionReplaysCashFlowsAfterPreviousAnchor(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1600.0000")
	previousBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1000.0000"}
	previousAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1200.0000"}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-01",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, previousBefore), AfterJSON: mustAccountStateJSON(t, previousAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}).Error; err != nil {
		t.Fatalf("seed previous account correction: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-01-05", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed capital flow after previous correction: %v", err)
	}
	voidedBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1700.0000"}
	voidedAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1600.0000"}
	voidedCorrection := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-10",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, voidedBefore), AfterJSON: mustAccountStateJSON(t, voidedAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}
	if err := db.Create(&voidedCorrection).Error; err != nil {
		t.Fatalf("seed account correction to void: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, voidedCorrection.ID, VoidInput{VoidReason: "wrong correction"}); err != nil {
		t.Fatalf("void account correction: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("load cash holding: %v", err)
	}
	if cash.MarketValue != "1700.0000" {
		t.Fatalf("cash after void correction = %s, want previous correction cash plus later flow 1700.0000", cash.MarketValue)
	}
}

func TestVoidAccountCorrectionIgnoresLaterNonCashAccountCorrectionWhenRestoringCash(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	cash := seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "900.0000")
	cashBefore := accountCorrectionState{AccountID: scope.Account.ID, CashHoldingID: &cash.ID, CashBalance: "1000.0000", CalculatedTotalAssets: "1000.0000"}
	cashAfter := accountCorrectionState{AccountID: scope.Account.ID, CashHoldingID: &cash.ID, CashBalance: "900.0000", CalculatedTotalAssets: "900.0000"}
	cashCorrection := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-05",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, cashBefore), AfterJSON: mustAccountStateJSON(t, cashAfter),
		DiffJSON: "{}", Status: "effective", AdjustmentType: "cash_balance",
	}
	if err := db.Create(&cashCorrection).Error; err != nil {
		t.Fatalf("seed cash correction: %v", err)
	}
	nonCashState := accountCorrectionState{AccountID: scope.Account.ID, CashHoldingID: &cash.ID, CashBalance: "900.0000", CalculatedTotalAssets: "900.0000"}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-10",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, nonCashState), AfterJSON: mustAccountStateJSON(t, nonCashState),
		DiffJSON: "{}", Status: "effective", AdjustmentType: "error_fix",
	}).Error; err != nil {
		t.Fatalf("seed later non-cash account correction: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, cashCorrection.ID, VoidInput{VoidReason: "cash correction was wrong"}); err != nil {
		t.Fatalf("void cash correction: %v", err)
	}

	var reloaded holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&reloaded).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("cash after void correction = %s, want 1000.0000 because later non-cash correction must not anchor restore", reloaded.MarketValue)
	}
}

func TestVoidAccountCorrectionReplaysSameDayCashFlowsAfterPreviousAnchor(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1600.0000")
	previousBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1000.0000"}
	previousAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1200.0000"}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-01",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, previousBefore), AfterJSON: mustAccountStateJSON(t, previousAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}).Error; err != nil {
		t.Fatalf("seed previous account correction: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-01-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day capital flow after previous correction: %v", err)
	}
	voidedBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1700.0000"}
	voidedAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1600.0000"}
	voidedCorrection := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-10",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, voidedBefore), AfterJSON: mustAccountStateJSON(t, voidedAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}
	if err := db.Create(&voidedCorrection).Error; err != nil {
		t.Fatalf("seed account correction to void: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, voidedCorrection.ID, VoidInput{VoidReason: "wrong correction"}); err != nil {
		t.Fatalf("void account correction: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("load cash holding: %v", err)
	}
	if cash.MarketValue != "1700.0000" {
		t.Fatalf("cash after void correction = %s, want same-day flow replayed for 1700.0000", cash.MarketValue)
	}
}

func TestVoidAccountCorrectionReplaysSameDayTransactionsAfterLegacyAnchor(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1600.0000")
	previousBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1000.0000"}
	previousAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1200.0000"}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-01",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, previousBefore), AfterJSON: mustAccountStateJSON(t, previousAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}).Error; err != nil {
		t.Fatalf("seed legacy account correction: %v", err)
	}
	if err := db.Create(&txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: scope.CashAsset.ID, TxType: "interest", TxDate: "2026-01-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day transaction after legacy correction: %v", err)
	}
	voidedBefore := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1700.0000"}
	voidedAfter := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1600.0000"}
	voidedCorrection := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-10",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, voidedBefore), AfterJSON: mustAccountStateJSON(t, voidedAfter),
		Status: "effective", AdjustmentType: "cash_balance",
	}
	if err := db.Create(&voidedCorrection).Error; err != nil {
		t.Fatalf("seed account correction to void: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, voidedCorrection.ID, VoidInput{VoidReason: "wrong correction"}); err != nil {
		t.Fatalf("void account correction: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("load cash holding: %v", err)
	}
	if cash.MarketValue != "1700.0000" {
		t.Fatalf("cash after void correction = %s, want same-day transaction replayed for 1700.0000", cash.MarketValue)
	}
}

func TestVoidHoldingCorrectionReplaysSameDayTransactionsAfterLegacyAnchor(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	quantity := "1.00000000"
	cost := "1200.0000"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1200.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	previousBefore := current
	previousBefore.MarketValue = "1000.0000"
	previousAfter := current
	previousAfter.MarketValue = "1000.0000"
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-01-01", Source: "manual", BeforeJSON: mustHoldingJSON(t, previousBefore),
		AfterJSON: mustHoldingJSON(t, previousAfter), Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed legacy holding correction: %v", err)
	}
	if err := db.Create(&txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: stock.ID, HoldingID: &current.ID, TxType: "buy", TxDate: "2026-01-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", Fee: "0.0000", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day holding transaction: %v", err)
	}
	voidedBefore := current
	voidedAfter := current
	voidedAfter.MarketValue = "1100.0000"
	voidedCorrection := correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-01-10", Source: "manual", BeforeJSON: mustHoldingJSON(t, voidedBefore),
		AfterJSON: mustHoldingJSON(t, voidedAfter), Status: "effective",
	}
	if err := db.Create(&voidedCorrection).Error; err != nil {
		t.Fatalf("seed holding correction to void: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, voidedCorrection.ID, VoidInput{VoidReason: "wrong correction"}); err != nil {
		t.Fatalf("void holding correction: %v", err)
	}

	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1200.0000" {
		t.Fatalf("holding market value = %s, want same-day transaction replayed for 1200.0000", reloaded.MarketValue)
	}
}

func TestVoidHoldingCorrectionPreservesLaterEffectiveCorrection(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1200.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	firstBefore := current
	firstBefore.MarketValue = "1000.0000"
	firstAfter := current
	firstAfter.MarketValue = "1100.0000"
	first := correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-01-01", Source: "manual", BeforeJSON: mustHoldingJSON(t, firstBefore),
		AfterJSON: mustHoldingJSON(t, firstAfter), Status: "effective",
	}
	if err := db.Create(&first).Error; err != nil {
		t.Fatalf("seed first holding correction: %v", err)
	}
	secondBefore := firstAfter
	secondAfter := current
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-02-01", Source: "manual", BeforeJSON: mustHoldingJSON(t, secondBefore),
		AfterJSON: mustHoldingJSON(t, secondAfter), Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed second holding correction: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, first.ID, VoidInput{VoidReason: "wrong older correction"}); err != nil {
		t.Fatalf("void older holding correction: %v", err)
	}

	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1200.0000" {
		t.Fatalf("holding market value = %s, want latest effective correction preserved at 1200.0000", reloaded.MarketValue)
	}
}

func TestDashboardBeginningAssetsUsesPreviousYearEndSnapshot(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1234.0000", MyEquityBookAmount: "0.0000", MyEquityEstimatedAmount: "0.0000",
		FamilyTrustAmount: "1234.0000",
	}).Error; err != nil {
		t.Fatalf("seed previous year-end snapshot: %v", err)
	}

	got, err := NewDashboardService(repository.NewDashboardRepository(db)).beginningAssets(ctx, 2027)

	if err != nil {
		t.Fatalf("beginning assets: %v", err)
	}
	if got != "1234.0000" {
		t.Fatalf("beginning assets = %s, want previous year-end snapshot 1234.0000", got)
	}
}

func TestDashboardSummaryUsesCurrentHoldingsForCurrentYearTrial(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1100.0000")
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-04-30", SnapshotType: "weekly", Status: "estimated",
		TotalAssets: "1000.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "900.0000",
	}).Error; err != nil {
		t.Fatalf("seed stale snapshot: %v", err)
	}

	summary, err := NewDashboardService(repository.NewDashboardRepository(db)).Summary(ctx, "family")

	if err != nil {
		t.Fatalf("dashboard summary: %v", err)
	}
	if summary.TotalAssets != "1100.0000" {
		t.Fatalf("total assets = %s, want current holdings 1100.0000", summary.TotalAssets)
	}
	if summary.MyEquityEstimatedAmount != "142.4000" {
		t.Fatalf("my estimated equity = %s, want trial based on current holdings 142.4000", summary.MyEquityEstimatedAmount)
	}
	if summary.EstimatedManagementShare != "32.4000" {
		t.Fatalf("estimated management share = %s, want current trial share 32.4000", summary.EstimatedManagementShare)
	}
	if summary.FamilyTrustAmount != "957.6000" {
		t.Fatalf("family trust amount = %s, want current holdings less estimated equity 957.6000", summary.FamilyTrustAmount)
	}
}

func TestDashboardSummaryWarnsWhenMyEquityExceedsTotalAssets(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "100.0000")
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "150.0000",
		Source: "test_initial_equity", Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed equity entry: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "0.0000", "0.0000")

	summary, err := NewDashboardService(repository.NewDashboardRepository(db)).Summary(ctx, "family")

	if err != nil {
		t.Fatalf("dashboard summary: %v", err)
	}
	if summary.FamilyTrustAmount != "-50.0000" {
		t.Fatalf("family trust amount = %s, want -50.0000", summary.FamilyTrustAmount)
	}
	if len(summary.Warnings) == 0 {
		t.Fatalf("warnings should include my equity exceeding total assets")
	}
}

func TestDashboardLatestDataSignalUsesCapitalFlow(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family", ToAccountID: &scope.Account.ID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-05-01",
		Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed capital flow: %v", err)
	}

	summary, err := NewDashboardService(repository.NewDashboardRepository(db)).Summary(ctx, "family")

	if err != nil {
		t.Fatalf("dashboard summary: %v", err)
	}
	if summary.LatestDataTime != "2026-05-01" {
		t.Fatalf("latest data time = %s, want capital flow date 2026-05-01", summary.LatestDataTime)
	}
	if summary.LatestSnapshotStatus != "capital_flow" {
		t.Fatalf("latest status = %s, want capital_flow", summary.LatestSnapshotStatus)
	}
}

func TestMonthlyReviewMarksAssetChangeIncompleteWhenMonthEndSnapshotMissing(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "month_end", Status: "confirmed",
		TotalAssets: "1000.0000",
	}).Error; err != nil {
		t.Fatalf("seed prior month-end snapshot: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-04-20", SnapshotType: "weekly", Status: "confirmed",
		TotalAssets: "1100.0000",
	}).Error; err != nil {
		t.Fatalf("seed fallback weekly snapshot: %v", err)
	}

	review, err := NewDashboardService(repository.NewDashboardRepository(db)).MonthlyReview(ctx, "2026-04")

	if err != nil {
		t.Fatalf("monthly review: %v", err)
	}
	if review.DataComplete {
		t.Fatalf("data complete = true, want false when exact month-end snapshot is missing")
	}
	if review.MonthEndAssets != "1100.0000" {
		t.Fatalf("month end assets = %s, want nearest effective fallback 1100.0000", review.MonthEndAssets)
	}
	if review.MonthlyProfit != "0.0000" {
		t.Fatalf("monthly profit = %s, want 0.0000 when asset data is incomplete", review.MonthlyProfit)
	}
}

func TestMonthlyReviewPrefersConfirmedMonthEndSnapshotOverSameDayWeekly(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "month_end", Status: "confirmed",
		TotalAssets: "1000.0000",
	}).Error; err != nil {
		t.Fatalf("seed prior month-end snapshot: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-04-30", SnapshotType: "month_end", Status: "confirmed",
		TotalAssets: "1200.0000",
	}).Error; err != nil {
		t.Fatalf("seed confirmed month-end snapshot: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-04-30", SnapshotType: "weekly", Status: "confirmed",
		TotalAssets: "1300.0000",
	}).Error; err != nil {
		t.Fatalf("seed same-day weekly snapshot: %v", err)
	}

	review, err := NewDashboardService(repository.NewDashboardRepository(db)).MonthlyReview(ctx, "2026-04")

	if err != nil {
		t.Fatalf("monthly review: %v", err)
	}
	if !review.DataComplete {
		t.Fatalf("data complete = false, want true with prior month-end and exact month-end snapshots")
	}
	if review.MonthEndAssets != "1200.0000" {
		t.Fatalf("month end assets = %s, want confirmed month-end amount 1200.0000", review.MonthEndAssets)
	}
	if review.MonthlyProfit != "200.0000" {
		t.Fatalf("monthly profit = %s, want 200.0000", review.MonthlyProfit)
	}
}

func TestMonthlyReviewIncludesCorrectionsAndIncomeContext(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-04-30", SnapshotType: "month_end", Status: "confirmed",
		TotalAssets: "1000.0000",
	}).Error; err != nil {
		t.Fatalf("seed start snapshot: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-05-31", SnapshotType: "month_end", Status: "confirmed",
		TotalAssets: "1040.0000",
	}).Error; err != nil {
		t.Fatalf("seed end snapshot: %v", err)
	}
	if err := db.Create(&txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: stock.ID, TxType: "dividend", TxDate: "2026-05-10",
		Currency: "CNY", ExchangeRate: "1", Amount: "12.5000", Fee: "0.0000",
		ReviewStatus: "pending", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed dividend transaction: %v", err)
	}
	if err := db.Create(&txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: scope.CashAsset.ID, TxType: "interest", TxDate: "2026-05-11",
		Currency: "CNY", ExchangeRate: "1", Amount: "3.2000", Fee: "0.0000",
		ReviewStatus: "reviewed", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed interest transaction: %v", err)
	}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-05-20",
		Source: "manual", SourceRemark: "确认单校正", AdjustmentType: "error_fix", Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed correction: %v", err)
	}

	review, err := NewDashboardService(repository.NewDashboardRepository(db)).MonthlyReview(ctx, "2026-05")

	if err != nil {
		t.Fatalf("monthly review: %v", err)
	}
	if review.CorrectionCount != 1 {
		t.Fatalf("correction count = %d, want 1", review.CorrectionCount)
	}
	if len(review.Corrections) != 1 || review.Corrections[0].SourceRemark != "确认单校正" {
		t.Fatalf("corrections = %#v, want seeded correction", review.Corrections)
	}
	if review.MonthlyDividend != "12.5000" {
		t.Fatalf("monthly dividend = %s, want 12.5000", review.MonthlyDividend)
	}
	if review.MonthlyInterest != "3.2000" {
		t.Fatalf("monthly interest = %s, want 3.2000", review.MonthlyInterest)
	}
}

func TestMonthlyReviewIncludesAssetAllocationChanges(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	bond := asset.Asset{Name: "bond", AssetClass: "bond", SubType: "bond", Market: "cn", Currency: "CNY", Status: "normal"}
	if err := db.Create(&bond).Error; err != nil {
		t.Fatalf("seed bond asset: %v", err)
	}
	start := seedConfirmedSnapshot(t, db, "2026-04-30", "month_end", "1000.0000")
	end := seedConfirmedSnapshot(t, db, "2026-05-31", "month_end", "1200.0000")
	if err := db.Create(&[]snapshot.SnapshotHolding{
		{SnapshotID: start.ID, AccountID: scope.Account.ID, HoldingID: 101, AssetID: stock.ID, AccountName: scope.Account.Name, AssetName: stock.Name, AssetClass: "stock", SubType: "stock", MarketValue: "600.0000", ValuationSource: "manual"},
		{SnapshotID: start.ID, AccountID: scope.Account.ID, HoldingID: 102, AssetID: bond.ID, AccountName: scope.Account.Name, AssetName: bond.Name, AssetClass: "bond", SubType: "bond", MarketValue: "400.0000", ValuationSource: "manual"},
		{SnapshotID: end.ID, AccountID: scope.Account.ID, HoldingID: 101, AssetID: stock.ID, AccountName: scope.Account.Name, AssetName: stock.Name, AssetClass: "stock", SubType: "stock", MarketValue: "900.0000", ValuationSource: "manual"},
		{SnapshotID: end.ID, AccountID: scope.Account.ID, HoldingID: 102, AssetID: bond.ID, AccountName: scope.Account.Name, AssetName: bond.Name, AssetClass: "bond", SubType: "bond", MarketValue: "300.0000", ValuationSource: "manual"},
	}).Error; err != nil {
		t.Fatalf("seed snapshot holdings: %v", err)
	}

	review, err := NewDashboardService(repository.NewDashboardRepository(db)).MonthlyReview(ctx, "2026-05")

	if err != nil {
		t.Fatalf("monthly review: %v", err)
	}
	allocationChanges := reflect.ValueOf(review).FieldByName("AllocationChanges")
	if !allocationChanges.IsValid() {
		t.Fatalf("monthly review should expose allocation changes")
	}
	if allocationChanges.Len() != 2 {
		t.Fatalf("allocation change count = %d, want 2", allocationChanges.Len())
	}
	var stockChange reflect.Value
	for index := 0; index < allocationChanges.Len(); index++ {
		item := allocationChanges.Index(index)
		if item.FieldByName("Key").String() == "stock" {
			stockChange = item
		}
	}
	if !stockChange.IsValid() {
		t.Fatalf("stock allocation change missing: %#v", allocationChanges.Interface())
	}
	startWeight := stockChange.FieldByName("StartWeight").String()
	endWeight := stockChange.FieldByName("EndWeight").String()
	weightDelta := stockChange.FieldByName("WeightDelta").String()
	if startWeight != "0.600000" || endWeight != "0.750000" || weightDelta != "0.150000" {
		t.Fatalf("stock weights = %s/%s/%s, want 0.600000/0.750000/0.150000", startWeight, endWeight, weightDelta)
	}
	marketValueDelta := stockChange.FieldByName("MarketValueDelta").String()
	if marketValueDelta != "300.0000" {
		t.Fatalf("stock market value delta = %s, want 300.0000", marketValueDelta)
	}
}

func TestAutoMigrateBackfillsAnnualSettlementActiveKey(t *testing.T) {
	db := newCrossModuleTestDB(t)
	item := settlementdomain.AnnualSettlement{
		Year: 2026, Status: "confirmed", BaseReturnRate: "0.04000000", ShareRatio: "0.60000000",
		EndingSnapshotID: 1, BeginningTotalAssets: "1000.0000", EndingTotalAssets: "1100.0000",
		WeightedPrincipal: "1000.0000", AnnualProfit: "100.0000", MyWeightedPrincipal: "100.0000",
		MyInvestmentProfit: "10.0000", FamilyWeightedPrincipal: "900.0000", FamilyProfit: "90.0000",
		FamilyBaseProfit: "36.0000", ExcessProfit: "54.0000", MyManagementShare: "32.4000",
		DistanceToThreshold: "0.0000",
	}
	if err := db.Session(&gorm.Session{SkipHooks: true}).Create(&item).Error; err != nil {
		t.Fatalf("seed legacy settlement without active key: %v", err)
	}

	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate legacy settlement: %v", err)
	}

	var reloaded settlementdomain.AnnualSettlement
	if err := db.First(&reloaded, item.ID).Error; err != nil {
		t.Fatalf("reload settlement: %v", err)
	}
	if reloaded.ActiveKey == nil || *reloaded.ActiveKey != "2026:confirmed" {
		t.Fatalf("active key = %v, want 2026:confirmed", reloaded.ActiveKey)
	}
}

func TestSettlementDetailReportsAdjustmentSumSeparately(t *testing.T) {
	trial := settlementToTrialView(settlementdomain.AnnualSettlement{
		Year: 2026, Status: "adjusted", MyInvestmentProfit: "10.0000", MyManagementShare: "32.4000",
	})

	trial = applySettlementAdjustmentsToTrial(trial, []settlementdomain.Adjustment{
		{Amount: "7.6000"},
		{Amount: "-2.0000"},
	})

	if trial.AdjustmentSum != "5.6000" {
		t.Fatalf("adjustment sum = %s, want 5.6000", trial.AdjustmentSum)
	}
	if trial.FinalEquityChange != "48.0000" {
		t.Fatalf("final equity change = %s, want 48.0000", trial.FinalEquityChange)
	}
}

func TestSettlementRuleCannotBeChangedAfterFinalSettlement(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	rule := settlementdomain.Rule{Year: 2026, BaseReturnRate: "0.04000000", ShareRatio: "0.60000000", Enabled: true}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatalf("seed settlement rule: %v", err)
	}
	seedConfirmedSettlementWithEquityEntries(t, db, 2026, 1, "10.0000", "32.4000")

	_, err := NewSettlementService(repository.NewSettlementRepository(db)).UpsertRule(ctx, 2026, SettlementRuleInput{
		BaseReturnRate: "0.05000000",
		ShareRatio:     "0.50000000",
		Enabled:        true,
		Remark:         "change historical rule",
	})

	if err == nil {
		t.Fatalf("changing a rule after final settlement should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_RULE_LOCKED" {
		t.Fatalf("error = %v, want SETTLEMENT_RULE_LOCKED", err)
	}
	var reloaded settlementdomain.Rule
	if err := db.First(&reloaded, rule.ID).Error; err != nil {
		t.Fatalf("reload settlement rule: %v", err)
	}
	if reloaded.BaseReturnRate != "0.04000000" || reloaded.ShareRatio != "0.60000000" {
		t.Fatalf("rule changed to %s/%s, want original values preserved", reloaded.BaseReturnRate, reloaded.ShareRatio)
	}
}

func TestEquityBalanceEstimateUsesLatestSnapshotOnOrBeforeBalanceDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	for _, item := range []snapshot.Snapshot{
		{SnapshotDate: "2026-06-30", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1040.0000"},
		{SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "estimated", TotalAssets: "1100.0000"},
	} {
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("seed snapshot %s: %v", item.SnapshotDate, err)
		}
	}

	balance, err := NewSettlementService(repository.NewSettlementRepository(db)).EquityBalance(ctx, "2026-06-30")

	if err != nil {
		t.Fatalf("equity balance: %v", err)
	}
	if balance.MyEquityEstimatedAmount != "104.0000" {
		t.Fatalf("estimated equity = %s, want 104.0000 from June snapshot instead of future year-end snapshot", balance.MyEquityEstimatedAmount)
	}
}

func TestEquityBalanceEstimateUsesEndingSnapshotDateForFlowsWhenSnapshotIsBeforeBalanceDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1040.0000",
	}).Error; err != nil {
		t.Fatalf("seed March snapshot: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", FlowDate: "2026-06-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed flow after ending snapshot: %v", err)
	}

	balance, err := NewSettlementService(repository.NewSettlementRepository(db)).EquityBalance(ctx, "2026-06-30")

	if err != nil {
		t.Fatalf("equity balance: %v", err)
	}
	if balance.MyEquityEstimatedAmount != "104.0000" {
		t.Fatalf("estimated equity = %s, want 104.0000 using flows only through snapshot date", balance.MyEquityEstimatedAmount)
	}
}

func TestSystemCashHoldingStatusCannotBeChangedThroughHoldingStatusAPI(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	cash := seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	_, err := service.SetStatus(ctx, cash.ID, "archived")

	if err == nil {
		t.Fatalf("system cash holding status change should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SYSTEM_CASH_ASSET_RESERVED" {
		t.Fatalf("error = %v, want SYSTEM_CASH_ASSET_RESERVED", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, cash.ID).Error; err != nil {
		t.Fatalf("reload system cash holding: %v", err)
	}
	if reloaded.Status != "holding" || reloaded.MarketValue != "1000.0000" {
		t.Fatalf("system cash holding = status %s value %s, want unchanged", reloaded.Status, reloaded.MarketValue)
	}
}

func TestHoldingListDefaultsToCurrentHoldingsOnly(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	cleared := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "0.0000", Status: "cleared", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed current holding: %v", err)
	}
	if err := db.Create(&cleared).Error; err != nil {
		t.Fatalf("seed cleared holding: %v", err)
	}
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	result, err := service.List(ctx, repository.HoldingFilters{})

	if err != nil {
		t.Fatalf("list holdings: %v", err)
	}
	if result.Total != 1 || result.Items[0].ID != current.ID {
		t.Fatalf("default holdings = %#v, want only current holding", result.Items)
	}
	all, err := service.List(ctx, repository.HoldingFilters{Status: "all"})
	if err != nil {
		t.Fatalf("list all holdings: %v", err)
	}
	if all.Total != 2 {
		t.Fatalf("all holdings total = %d, want 2", all.Total)
	}
}

func TestCreateHoldingCorrectionBeforeLaterEffectiveCorrectionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1200.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
		CorrectionDate: "2026-06-01", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed later correction: %v", err)
	}
	value := "1000.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID,
			CorrectionDate: "2026-05-01", Source: "manual", CorrectedMarketValue: &value,
		})

	if err == nil {
		t.Fatalf("creating a holding correction before a later effective correction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "CORRECTION_BEFORE_LATER_CORRECTION" {
		t.Fatalf("error = %v, want CORRECTION_BEFORE_LATER_CORRECTION", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1200.0000" {
		t.Fatalf("holding market value = %s, want later correction value preserved", reloaded.MarketValue)
	}
}

func TestCreateAccountCorrectionBeforeLaterEffectiveCorrectionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1200.0000")
	if err := db.Create(&correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-06-01",
		AdjustmentType: "cash_balance", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed later account correction: %v", err)
	}
	value := "1000.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-05-01",
			Source: "manual", CorrectedTotalAssets: &value, AdjustmentType: "cash_balance",
		})

	if err == nil {
		t.Fatalf("creating an account correction before a later effective correction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "CORRECTION_BEFORE_LATER_CORRECTION" {
		t.Fatalf("error = %v, want CORRECTION_BEFORE_LATER_CORRECTION", err)
	}
	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if cash.MarketValue != "1200.0000" {
		t.Fatalf("cash market value = %s, want later account correction value preserved", cash.MarketValue)
	}
}

func TestSystemCashHoldingCannotBeCorrectedThroughHoldingCorrection(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	cash := seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	value := "900.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &cash.ID,
			CorrectionDate: "2026-05-01", Source: "manual", CorrectedMarketValue: &value,
		})

	if err == nil {
		t.Fatalf("system cash holding correction through holding correction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SYSTEM_CASH_ASSET_RESERVED" {
		t.Fatalf("error = %v, want SYSTEM_CASH_ASSET_RESERVED", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, cash.ID).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("cash market value = %s, want unchanged", reloaded.MarketValue)
	}
}

func TestEquityBalanceEstimateIgnoresFutureCapitalFlowsAndEquityAdjustments(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-06-30", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1040.0000",
	}).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", FlowDate: "2026-12-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed future capital flow: %v", err)
	}
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-12-01", EntryType: "adjustment", Amount: "500.0000", Status: "effective", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed future equity adjustment: %v", err)
	}

	balance, err := NewSettlementService(repository.NewSettlementRepository(db)).EquityBalance(ctx, "2026-06-30")

	if err != nil {
		t.Fatalf("equity balance: %v", err)
	}
	if balance.MyEquityEstimatedAmount != "104.0000" {
		t.Fatalf("estimated equity = %s, want 104.0000 without future flows", balance.MyEquityEstimatedAmount)
	}
}

func TestSettlementTrialUsesEndingSnapshotDateAsPeriodEnd(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-06-30", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1040.0000",
		MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "104.0000", FamilyTrustAmount: "936.0000",
	}).Error; err != nil {
		t.Fatalf("seed mid-year snapshot: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", FlowDate: "2026-12-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed future capital flow: %v", err)
	}

	trial, err := NewSettlementService(repository.NewSettlementRepository(db)).Trial(ctx, 2026)

	if err != nil {
		t.Fatalf("trial: %v", err)
	}
	if trial.ExternalInSum != "0.0000" {
		t.Fatalf("external_in_sum = %s, want future flow after snapshot date ignored", trial.ExternalInSum)
	}
}

func TestCreateTransactionBeforeLaterNormalTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-02-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", Fee: "0.0000", Quantity: stringPtr("10.00000000"), Reason: "first buy",
	}); err != nil {
		t.Fatalf("seed later transaction: %v", err)
	}

	_, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-15",
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Quantity: stringPtr("5.00000000"), Reason: "backfilled buy",
	})

	if err == nil {
		t.Fatalf("creating a transaction before a later normal transaction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "TRANSACTION_BEFORE_LATER_TRANSACTION" {
		t.Fatalf("error = %v, want TRANSACTION_BEFORE_LATER_TRANSACTION", err)
	}
	var txCount int64
	if err := db.Model(&txdomain.Transaction{}).Where("account_id = ? AND asset_id = ?", scope.Account.ID, stock.ID).Count(&txCount).Error; err != nil {
		t.Fatalf("count transactions: %v", err)
	}
	if txCount != 1 {
		t.Fatalf("transaction count = %d, want only the original transaction", txCount)
	}
}

func TestCreateHoldingCorrectionBeforeLaterNormalTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	txResult, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", Fee: "0.0000", Quantity: stringPtr("10.00000000"), Reason: "later buy",
		})
	if err != nil {
		t.Fatalf("seed later transaction: %v", err)
	}
	correctedValue := "800.0000"

	_, err = NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: txResult.HoldingID,
			CorrectionDate: "2026-02-01", Source: "manual", CorrectedMarketValue: &correctedValue,
		})

	if err == nil {
		t.Fatalf("creating a holding correction before later normal transactions should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "CORRECTION_BEFORE_LATER_TRANSACTION" {
		t.Fatalf("error = %v, want CORRECTION_BEFORE_LATER_TRANSACTION", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, *txResult.HoldingID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("holding market value = %s, want later transaction state preserved", reloaded.MarketValue)
	}
}

func TestCreateAccountCorrectionBeforeLaterNormalCapitalFlowIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	toAccountID := scope.Account.ID
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateCapitalFlow(ctx, CapitalFlowInput{
			FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-03-01",
		}); err != nil {
		t.Fatalf("seed later capital flow: %v", err)
	}
	correctedTotal := "1200.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
			Source: "manual", CorrectedTotalAssets: &correctedTotal, AdjustmentType: "cash_balance",
		})

	if err == nil {
		t.Fatalf("creating an account correction before later normal capital flows should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "CORRECTION_BEFORE_LATER_TRANSACTION" {
		t.Fatalf("error = %v, want CORRECTION_BEFORE_LATER_TRANSACTION", err)
	}
	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash holding: %v", err)
	}
	if cash.MarketValue != "1500.0000" {
		t.Fatalf("cash market value = %s, want later capital flow state preserved", cash.MarketValue)
	}
}

func TestCreateAccountCorrectionBeforeLaterReinvestTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	stock := seedStockAsset(t, db)
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "dividend", DividendType: "reinvest", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", Fee: "0.0000", Quantity: stringPtr("2.00000000"),
		}); err != nil {
		t.Fatalf("seed later reinvest transaction: %v", err)
	}
	correctedTotal := "1200.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-02-01",
			Source: "manual", CorrectedTotalAssets: &correctedTotal, AdjustmentType: "cash_balance",
		})

	if err == nil {
		t.Fatalf("creating an account correction before later reinvest transactions should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "CORRECTION_BEFORE_LATER_TRANSACTION" {
		t.Fatalf("error = %v, want CORRECTION_BEFORE_LATER_TRANSACTION", err)
	}
}

func TestConfirmedYearEndSnapshotLocksSameYearTransactionMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	confirmedAt := time.Now()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1000.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "900.0000", ConfirmedAt: &confirmedAt,
	}).Error; err != nil {
		t.Fatalf("seed confirmed year-end snapshot: %v", err)
	}

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-12-15",
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Quantity: stringPtr("5.00000000"), Reason: "late edit after year end",
		})

	if err == nil {
		t.Fatalf("same-year transaction after confirmed year-end snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "YEAR_END_SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want YEAR_END_SNAPSHOT_LOCKED", err)
	}
}

func TestConfirmedYearEndSnapshotLocksSettlementRuleMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	confirmedAt := time.Now()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-12-31", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1000.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "900.0000", ConfirmedAt: &confirmedAt,
	}).Error; err != nil {
		t.Fatalf("seed confirmed year-end snapshot: %v", err)
	}

	_, err := NewSettlementService(repository.NewSettlementRepository(db)).
		UpsertRule(ctx, 2026, SettlementRuleInput{
			BaseReturnRate: "0.05000000",
			ShareRatio:     "0.50000000",
			Enabled:        true,
			Remark:         "change after year-end snapshot",
		})

	if err == nil {
		t.Fatalf("settlement rule mutation after confirmed year-end snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "YEAR_END_SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want YEAR_END_SNAPSHOT_LOCKED", err)
	}
}

func TestConfirmSettlementRequiresNaturalYearEndSnapshotDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	confirmedAt := time.Now()
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-12-30", SnapshotType: "year_end", Status: "confirmed",
		TotalAssets: "1100.0000", MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000",
		FamilyTrustAmount: "1000.0000", ConfirmedAt: &confirmedAt,
	}).Error; err != nil {
		t.Fatalf("seed non-natural year-end snapshot: %v", err)
	}

	_, err := NewSettlementService(repository.NewSettlementRepository(db)).
		Confirm(ctx, 2026, SettlementConfirmInput{Remark: "confirm with wrong year-end date"})

	if err == nil {
		t.Fatalf("confirming settlement with non-Dec-31 year-end snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETTLEMENT_YEAR_END_DATE_INVALID" {
		t.Fatalf("error = %v, want SETTLEMENT_YEAR_END_DATE_INVALID", err)
	}
}

func TestConfirmedSetupHoldingMutationAfterLaterTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	quantity := "10.00000000"
	cost := "1000.0000"
	initialHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1000.0000", Status: "holding", Source: "setup_initial", SourceRefID: &item.ID,
	}
	if err := db.Create(&initialHolding).Error; err != nil {
		t.Fatalf("seed setup holding: %v", err)
	}
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-02-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Quantity: stringPtr("5.00000000"), Reason: "later buy",
		}); err != nil {
		t.Fatalf("seed later transaction: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateInitialHolding(ctx, initialHolding.ID, SetupHoldingInput{MarketValue: "800.0000"})

	if err == nil {
		t.Fatalf("confirmed setup holding mutation after later transaction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, initialHolding.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.MarketValue != "1500.0000" {
		t.Fatalf("holding market value = %s, want later transaction state preserved", reloaded.MarketValue)
	}
}

func TestConfirmedSetupAccountMutationAfterLaterCapitalFlowIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	toAccountID := scope.Account.ID
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateCapitalFlow(ctx, CapitalFlowInput{
			FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
			Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", FlowDate: "2026-02-01",
		}); err != nil {
		t.Fatalf("seed later capital flow: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateAccountItem(ctx, item.ID, SetupAccountInput{
			CurrentTotalAssets: "0.0000",
			YTDProfit:          "0.0000",
		})

	if err == nil {
		t.Fatalf("confirmed setup account mutation after later capital flow should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
}

func TestConfirmedSetupAccountMutationAfterSameDayCapitalFlowIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", FlowDate: "2026-01-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day capital flow: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateAccountItem(ctx, item.ID, SetupAccountInput{
			CurrentTotalAssets: "0.0000",
			YTDProfit:          "0.0000",
		})

	if err == nil {
		t.Fatalf("confirmed setup account mutation after same-day capital flow should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
}

func TestGeneratedSnapshotEquityEstimateUsesBuiltTotalAssets(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1100.0000")
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1000.0000",
		MyEquityBookAmount: "100.0000", MyEquityEstimatedAmount: "100.0000", FamilyTrustAmount: "900.0000",
	}).Error; err != nil {
		t.Fatalf("seed previous snapshot: %v", err)
	}

	result, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-06-30", SnapshotType: "weekly"})

	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	var generated snapshot.Snapshot
	if err := db.First(&generated, result.SnapshotID).Error; err != nil {
		t.Fatalf("reload generated snapshot: %v", err)
	}
	if generated.TotalAssets != "1100.0000" || generated.MyEquityEstimatedAmount != "142.4000" {
		t.Fatalf("generated snapshot total/equity = %s/%s, want 1100.0000/142.4000 from built holdings total", generated.TotalAssets, generated.MyEquityEstimatedAmount)
	}
}

func TestSnapshotBeforeLaterFinancialActivityIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-06-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "1000.0000", Fee: "0.0000", Quantity: stringPtr("10.00000000"), Reason: "later buy",
		}); err != nil {
		t.Fatalf("seed later transaction: %v", err)
	}

	_, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-05-31", SnapshotType: "month_end"})

	if err == nil {
		t.Fatalf("snapshot before later financial activity should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_REQUIRES_REBUILD_ENGINE" {
		t.Fatalf("error = %v, want SNAPSHOT_REQUIRES_REBUILD_ENGINE", err)
	}
}

func TestSnapshotGenerationAfterInvalidationUsesHistoricalStateBeforeLaterActivity(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	setupItem.CashBalance = "1000.0000"
	setupItem.CurrentTotalAssets = "1000.0000"
	setupItem.HoldingMarketValueSum = "1000.0000"
	setupItem.EstimatedBeginningPrincipal = "1000.0000"
	if err := db.Save(&setupItem).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	oldSnapshot := seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "1000.0000")
	toAccountID := scope.Account.ID
	txService := NewTransactionService(repository.NewTransactionRepository(db))
	if _, err := txService.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", FlowDate: "2026-04-01",
	}); err != nil {
		t.Fatalf("seed later capital flow: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	if _, err := snapshotService.Invalidate(ctx, oldSnapshot.ID, SnapshotRebuildInput{Reason: "补录历史流水"}); err != nil {
		t.Fatalf("invalidate old snapshot: %v", err)
	}
	if _, err := txService.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-03-15",
	}); err != nil {
		t.Fatalf("create historical capital flow after invalidation: %v", err)
	}

	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})

	if err != nil {
		t.Fatalf("generate historical snapshot: %v", err)
	}
	var generated snapshot.Snapshot
	if err := db.First(&generated, result.SnapshotID).Error; err != nil {
		t.Fatalf("reload generated snapshot: %v", err)
	}
	if generated.TotalAssets != "1100.0000" {
		t.Fatalf("snapshot total assets = %s, want 1100.0000 from setup cash plus historical flow only", generated.TotalAssets)
	}
}

func TestSettlementTrialSnapshotUsesBusinessPriorityForSameDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	confirmed := seedConfirmedSnapshot(t, db, "2026-06-30", "month_end", "1000.0000")
	estimatedKey := "2026-06-30:weekly"
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-06-30", SnapshotType: "weekly", Status: "estimated",
		ActiveKey: &estimatedKey, TotalAssets: "2000.0000",
	}).Error; err != nil {
		t.Fatalf("seed estimated snapshot: %v", err)
	}

	ending, err := repository.NewSettlementRepository(db).GetTrialEndingSnapshot(ctx, 2026)

	if err != nil {
		t.Fatalf("load trial ending snapshot: %v", err)
	}
	if ending.ID != confirmed.ID || ending.TotalAssets != "1000.0000" {
		t.Fatalf("ending snapshot = id %d total %s, want confirmed month-end id %d total 1000.0000", ending.ID, ending.TotalAssets, confirmed.ID)
	}
}

func TestConfirmedSetupHoldingMutationAfterLaterAccountFlowIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, item := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	initialHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "setup_initial", SourceRefID: &item.ID,
	}
	if err := db.Create(&initialHolding).Error; err != nil {
		t.Fatalf("seed setup holding: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-02-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed later capital flow: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateInitialHolding(ctx, initialHolding.ID, SetupHoldingInput{
			AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1", MarketValue: "900.0000",
		})

	if err == nil {
		t.Fatalf("confirmed setup holding mutation after later account flow should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, initialHolding.ID).Error; err != nil {
		t.Fatalf("reload setup holding: %v", err)
	}
	if reloaded.MarketValue != "1000.0000" {
		t.Fatalf("setup holding market value = %s, want unchanged", reloaded.MarketValue)
	}
	_ = batch
}

func TestConfirmedSetupHoldingMutationAfterSameDayTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	quantity := "10.00000000"
	cost := "1000.0000"
	initialHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1000.0000", Status: "holding", Source: "setup_initial", SourceRefID: &item.ID,
	}
	if err := db.Create(&initialHolding).Error; err != nil {
		t.Fatalf("seed setup holding: %v", err)
	}
	if err := db.Create(&txdomain.Transaction{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day transaction: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateInitialHolding(ctx, initialHolding.ID, SetupHoldingInput{MarketValue: "1000.0000"})

	if err == nil {
		t.Fatalf("confirmed setup holding mutation after same-day transaction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
}

func TestConfirmedSetupCreateAccountItemForExistingAccountAfterLaterFlowIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	confirmedAt := time.Now()
	batch := setup.Batch{Name: "initial", StartYear: 2026, SetupDate: "2026-01-01", Status: "confirmed", ConfirmedAt: &confirmedAt}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	toAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-02-01", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed later capital flow: %v", err)
	}

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		CreateAccountItem(ctx, batch.ID, SetupAccountInput{
			OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, AccountName: scope.Account.Name,
			AccountType: "brokerage", Currency: "CNY", CurrentTotalAssets: "1000.0000",
			YTDProfit: "0.0000", YTDExternalIn: "0.0000", YTDExternalOut: "0.0000", ConsumeAmount: "0.0000",
		})

	if err == nil {
		t.Fatalf("creating confirmed setup account item for account with later flow should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SETUP_DOWNSTREAM_ACTIVITY_EXISTS" {
		t.Fatalf("error = %v, want SETUP_DOWNSTREAM_ACTIVITY_EXISTS", err)
	}
	var count int64
	if err := db.Model(&setup.AccountItem{}).Where("setup_batch_id = ?", batch.ID).Count(&count).Error; err != nil {
		t.Fatalf("count setup account items: %v", err)
	}
	if count != 0 {
		t.Fatalf("setup account item count = %d, want 0", count)
	}
}

func TestConfirmedMonthEndSnapshotLocksEarlierTransactionMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "1000.0000")

	_, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
			Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Quantity: stringPtr("5.00000000"), Reason: "backfill before snapshot",
		})

	if err == nil {
		t.Fatalf("transaction before a confirmed month-end snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want SNAPSHOT_LOCKED", err)
	}
}

func TestConfirmedMonthEndSnapshotLocksEarlierCorrectionMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "1000.0000")
	correctedValue := "900.0000"

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
			CorrectionDate: "2026-03-15", Source: "manual", CorrectedMarketValue: &correctedValue,
		})

	if err == nil {
		t.Fatalf("correction before a confirmed month-end snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want SNAPSHOT_LOCKED", err)
	}
}

func TestConfirmedSnapshotLocksConfirmedSetupMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	seedConfirmedSnapshot(t, db, "2026-01-31", "month_end", "1000.0000")

	_, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateAccountItem(ctx, item.ID, SetupAccountInput{
			OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, AccountName: scope.Account.Name,
			AccountType: "brokerage", Currency: "CNY", CurrentTotalAssets: "900.0000",
			YTDProfit: "0.0000", YTDExternalIn: "0.0000", YTDExternalOut: "0.0000", ConsumeAmount: "0.0000",
		})

	if err == nil {
		t.Fatalf("confirmed setup mutation covered by a confirmed snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want SNAPSHOT_LOCKED", err)
	}
}

func TestConfirmEstimatedSnapshotAfterCoveredFinancialMutationIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	seed := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	result, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	txResult, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
			Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000", Quantity: stringPtr("1.00000000"), Reason: "covered mutation",
		})
	if err != nil {
		t.Fatalf("create covered mutation: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := db.Model(&txdomain.Transaction{}).Where("id = ?", txResult.TransactionID).
		Updates(map[string]any{"created_at": later, "updated_at": later}).Error; err != nil {
		t.Fatalf("move transaction timestamps forward: %v", err)
	}

	_, err = NewSnapshotService(repository.NewSnapshotRepository(db)).
		Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm"})

	if err == nil {
		t.Fatalf("confirming stale estimated snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_STALE" {
		t.Fatalf("error = %v, want SNAPSHOT_STALE", err)
	}
}

func TestSnapshotConfirmIgnoresLaterTransactionHoldingMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	seed := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: stringPtr("10.00000000"), MarketValue: "1000.0000", CostAmount: stringPtr("1000.0000"),
		Status: "holding", Source: "manual",
	}
	if err := db.Create(&seed).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-04-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
			Quantity: stringPtr("1.00000000"), Reason: "after snapshot date",
		}); err != nil {
		t.Fatalf("create later transaction: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := db.Model(&holding.Holding{}).Where("account_id = ? AND asset_id = ?", scope.Account.ID, stock.ID).
		Update("updated_at", later).Error; err != nil {
		t.Fatalf("move holding timestamp forward: %v", err)
	}

	_, err = snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm"})

	if err != nil {
		t.Fatalf("confirm snapshot after later transaction: %v", err)
	}
	var confirmed snapshot.Snapshot
	if err := db.First(&confirmed, result.SnapshotID).Error; err != nil {
		t.Fatalf("reload confirmed snapshot: %v", err)
	}
	if confirmed.Status != "confirmed" {
		t.Fatalf("snapshot status = %s, want confirmed", confirmed.Status)
	}
}

func TestSnapshotConfirmRejectsSetupMutationAfterGeneration(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, item := seedConfirmedSetup(t, db, scope.Account.ID)
	setupAccountItemID := item.ID
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: scope.CashAsset.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "setup_cash", SourceRefID: &setupAccountItemID,
	}).Error; err != nil {
		t.Fatalf("seed setup cash holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	if _, err := NewSetupService(repository.NewSetupRepository(db)).
		UpdateAccountItem(ctx, item.ID, SetupAccountInput{
			CurrentTotalAssets: "900.0000",
			YTDProfit:          "0.0000",
			YTDExternalIn:      "0.0000",
			YTDExternalOut:     "0.0000",
			ConsumeAmount:      "0.0000",
			Remark:             "fix setup amount after snapshot generation",
		}); err != nil {
		t.Fatalf("update setup account item: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := db.Model(&setup.AccountItem{}).Where("id = ?", item.ID).Update("updated_at", later).Error; err != nil {
		t.Fatalf("move setup account item timestamp forward: %v", err)
	}

	_, err = snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm stale setup snapshot"})

	if err == nil {
		t.Fatalf("confirming snapshot after covered setup mutation should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_STALE" {
		t.Fatalf("error = %v, want SNAPSHOT_STALE", err)
	}
}

func TestSnapshotConfirmRejectsSettlementRuleMutationAfterGeneration(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: batch.SetupDate, EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: scope.CashAsset.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "setup_cash", SourceRefID: &setupItem.ID,
	}).Error; err != nil {
		t.Fatalf("seed setup cash holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	rule, err := NewSettlementService(repository.NewSettlementRepository(db)).UpsertRule(ctx, 2026, SettlementRuleInput{
		BaseReturnRate: "0.05000000", ShareRatio: "0.50000000", Enabled: true, Remark: "change after snapshot generation",
	})
	if err != nil {
		t.Fatalf("upsert settlement rule: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := db.Model(&settlementdomain.Rule{}).Where("id = ?", rule.ID).
		Updates(map[string]any{"created_at": later, "updated_at": later}).Error; err != nil {
		t.Fatalf("move settlement rule timestamps forward: %v", err)
	}

	_, err = snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm stale rule snapshot"})

	if err == nil {
		t.Fatalf("confirming snapshot after covered settlement rule mutation should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_STALE" {
		t.Fatalf("error = %v, want SNAPSHOT_STALE", err)
	}
}

func TestSnapshotConfirmRejectsMasterDataMutationAfterGeneration(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "test",
	}).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	accountService := NewAccountService(
		repository.NewAccountRepository(db),
		repository.NewOwnerRepository(db),
		repository.NewChannelRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)
	if _, err := accountService.Update(ctx, scope.Account.ID, AccountInput{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, Name: "renamed account",
		AccountType: scope.Account.AccountType, Currency: scope.Account.Currency,
	}); err != nil {
		t.Fatalf("update account name: %v", err)
	}
	later := time.Now().Add(time.Hour)
	if err := db.Model(&auditdomain.Log{}).
		Where("entity_type = ? AND entity_id = ? AND action = ?", "account", scope.Account.ID, "account_updated").
		Updates(map[string]any{"created_at": later, "updated_at": later}).Error; err != nil {
		t.Fatalf("move account audit timestamp forward: %v", err)
	}

	_, err = snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm stale master data snapshot"})

	if err == nil {
		t.Fatalf("confirming snapshot after master data mutation should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_STALE" {
		t.Fatalf("error = %v, want SNAPSHOT_STALE", err)
	}
}

func TestSnapshotConfirmIgnoresUnrelatedMasterDataMutationAfterGeneration(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "test",
	}).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	later := time.Now().Add(time.Hour)
	unrelatedAudit := auditdomain.Log{EntityType: "tag", EntityID: 999999, Action: "tag_created"}
	unrelatedAudit.CreatedAt = later
	unrelatedAudit.UpdatedAt = later
	if err := db.Create(&unrelatedAudit).Error; err != nil {
		t.Fatalf("seed unrelated tag audit: %v", err)
	}

	if _, err := snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm"}); err != nil {
		t.Fatalf("confirm snapshot after unrelated master data mutation should succeed: %v", err)
	}
}

func TestSnapshotTagAllocationUsesSnapshotTagNames(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	tagService := NewTagService(repository.NewTagRepository(db))
	firstTag, err := tagService.Create(ctx, TagInput{Name: "snapshot tag", Color: "#111111"})
	if err != nil {
		t.Fatalf("create first tag: %v", err)
	}
	secondTag, err := tagService.Create(ctx, TagInput{Name: "current tag", Color: "#222222"})
	if err != nil {
		t.Fatalf("create second tag: %v", err)
	}
	holdingService := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)
	holdingItem, err := holdingService.Create(ctx, HoldingInput{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", TagIDs: []uint64{firstTag.ID},
	})
	if err != nil {
		t.Fatalf("create tagged holding: %v", err)
	}
	snapshotResult, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	if _, err := holdingService.Update(ctx, holdingItem.ID, HoldingInput{TagIDs: []uint64{secondTag.ID}}); err != nil {
		t.Fatalf("change current holding tag: %v", err)
	}

	allocation, err := NewDashboardService(repository.NewDashboardRepository(db)).
		Allocation(ctx, "tag", snapshotResult.SnapshotID)

	if err != nil {
		t.Fatalf("snapshot tag allocation: %v", err)
	}
	if len(allocation.Items) != 1 {
		t.Fatalf("allocation item count = %d, want 1", len(allocation.Items))
	}
	if allocation.Items[0].Name != firstTag.Name {
		t.Fatalf("snapshot tag allocation name = %s, want %s", allocation.Items[0].Name, firstTag.Name)
	}
}

func TestYearEndSnapshotMustUseNaturalYearEndDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()

	_, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-12-30", SnapshotType: "year_end"})

	if err == nil {
		t.Fatalf("year_end snapshot on non Dec 31 should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "YEAR_END_SNAPSHOT_DATE_INVALID" {
		t.Fatalf("error = %v, want YEAR_END_SNAPSHOT_DATE_INVALID", err)
	}

	activeKey := "2026-12-30:year_end"
	item := snapshot.Snapshot{
		SnapshotDate: "2026-12-30", SnapshotType: "year_end", Status: "estimated",
		ActiveKey: &activeKey, TotalAssets: "1000.0000",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed invalid year_end snapshot: %v", err)
	}
	_, err = NewSnapshotService(repository.NewSnapshotRepository(db)).
		Confirm(ctx, item.ID, SnapshotConfirmInput{Remark: "confirm"})
	if err == nil {
		t.Fatalf("confirming non Dec 31 year_end snapshot should fail")
	}
	apiErr, ok = err.(apierrors.APIError)
	if !ok || apiErr.Code != "YEAR_END_SNAPSHOT_DATE_INVALID" {
		t.Fatalf("error = %v, want YEAR_END_SNAPSHOT_DATE_INVALID", err)
	}
}

func TestCurrentDashboardHoldingsIncludeDisabledAccountsWithActiveHoldings(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	disabledAccount := account.Account{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, Name: "disabled account",
		AccountType: "brokerage", Currency: "CNY", Status: "disabled",
	}
	if err := db.Create(&disabledAccount).Error; err != nil {
		t.Fatalf("seed disabled account: %v", err)
	}
	for _, item := range []holding.Holding{
		{AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1", MarketValue: "1000.0000", Status: "holding", Source: "manual"},
		{AccountID: disabledAccount.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1", MarketValue: "500.0000", Status: "holding", Source: "manual"},
	} {
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("seed holding: %v", err)
		}
	}

	total, err := repository.NewDashboardRepository(db).SumCurrentHoldings(ctx)

	if err != nil {
		t.Fatalf("sum current holdings: %v", err)
	}
	if total != "1500.0000" {
		t.Fatalf("current holdings total = %s, want disabled account with active holdings included", total)
	}
}

func TestCurrentDashboardHoldingsIncludeDisabledAssetsWithActiveHoldings(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	stock.Status = "disabled"
	if err := db.Save(&stock).Error; err != nil {
		t.Fatalf("disable stock asset: %v", err)
	}
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}

	total, err := repository.NewDashboardRepository(db).SumCurrentHoldings(ctx)

	if err != nil {
		t.Fatalf("sum current holdings: %v", err)
	}
	if total != "500.0000" {
		t.Fatalf("current holdings total = %s, want disabled asset with active holding included", total)
	}
}

func TestDisabledAssetWithActiveHoldingCanStillBeSold(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "0.0000")
	stock := seedStockAsset(t, db)
	qty := "10.00000000"
	cost := "1000.0000"
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &qty, MarketValue: "1000.0000", CostAmount: &cost, Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	stock.Status = "disabled"
	if err := db.Save(&stock).Error; err != nil {
		t.Fatalf("disable stock asset: %v", err)
	}

	result, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-02",
			Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
			Quantity: stringPtr("1.00000000"), Reason: "exit disabled asset",
		})

	if err != nil {
		t.Fatalf("sell disabled asset with active holding should pass: %v", err)
	}
	if result.Holding == nil || result.Holding.Quantity == nil || *result.Holding.Quantity != "9.00000000" {
		t.Fatalf("holding after sell = %+v, want remaining quantity 9", result.Holding)
	}
}

func TestSnapshotGenerationIncludesDisabledAccountWithActiveHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	scope.Account.Status = "disabled"
	if err := db.Save(&scope.Account).Error; err != nil {
		t.Fatalf("disable account: %v", err)
	}
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}

	result, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})

	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	var reloaded snapshot.Snapshot
	if err := db.First(&reloaded, result.SnapshotID).Error; err != nil {
		t.Fatalf("reload snapshot: %v", err)
	}
	if reloaded.TotalAssets != "500.0000" {
		t.Fatalf("snapshot total assets = %s, want disabled account active holding included", reloaded.TotalAssets)
	}
}

func TestSetupYTDMyFlowsFeedSettlementAndEquityLedger(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch := setup.Batch{Name: "mid-year setup", StartYear: 2026, SetupDate: "2026-06-30", Status: "draft"}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	setupService := NewSetupService(repository.NewSetupRepository(db))
	_, err := setupService.CreateAccountItem(ctx, batch.ID, SetupAccountInput{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, AccountName: scope.Account.Name,
		AccountType: "brokerage", Currency: "CNY", CurrentTotalAssets: "1300.0000", YTDProfit: "100.0000",
		YTDExternalIn: "300.0000", YTDExternalOut: "100.0000", ConsumeAmount: "50.0000",
		MyYTDExternalIn: "120.0000", MyYTDExternalOut: "40.0000", MyConsumeAmount: "10.0000",
	})
	if err != nil {
		t.Fatalf("create setup account item: %v", err)
	}
	if _, err := setupService.Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "100.0000", ConfirmRemark: "confirm my setup flows",
	}); err != nil {
		t.Fatalf("confirm setup: %v", err)
	}

	balance, err := repository.NewDashboardRepository(db).SumEquityBalance(ctx, "2026-12-31")
	if err != nil {
		t.Fatalf("sum equity balance: %v", err)
	}
	if balance != "170.0000" {
		t.Fatalf("equity balance = %s, want initial 100 + my in 120 - my out/consume 50", balance)
	}

	trial, err := NewSettlementService(repository.NewSettlementRepository(db)).
		TrialWithEndingAssets(ctx, 2026, "2026-12-31", "1400.0000")
	if err != nil {
		t.Fatalf("calculate settlement trial: %v", err)
	}
	if trial.ExternalInSum != "300.0000" || trial.ExternalOutSum != "150.0000" {
		t.Fatalf("external flow sums = %s/%s, want 300/150", trial.ExternalInSum, trial.ExternalOutSum)
	}
	if trial.MyWeightedPrincipal != "170.0000" {
		t.Fatalf("my weighted principal = %s, want setup my flows included", trial.MyWeightedPrincipal)
	}
}

func TestAssetIdentityFieldsCannotChangeAfterBusinessReference(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	service := NewAssetService(repository.NewAssetRepository(db))

	_, err := service.Update(ctx, stock.ID, AssetInput{
		Name: "renamed stock", Code: *stock.Code, AssetClass: "fund", SubType: "fund",
		Market: stock.Market, Currency: stock.Currency,
	})

	if err == nil {
		t.Fatalf("asset identity update after business reference should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "ASSET_IDENTITY_LOCKED" {
		t.Fatalf("error = %v, want ASSET_IDENTITY_LOCKED", err)
	}

	updated, err := service.Update(ctx, stock.ID, AssetInput{
		Name: "renamed stock", Code: *stock.Code, AssetClass: stock.AssetClass, SubType: stock.SubType,
		Market: stock.Market, Currency: stock.Currency,
	})
	if err != nil {
		t.Fatalf("asset name update after business reference should pass: %v", err)
	}
	if updated.Name != "renamed stock" {
		t.Fatalf("asset name = %s, want renamed stock", updated.Name)
	}
}

func TestStatisticsAssetSeriesDedupesSameDateSnapshotsByBusinessPriority(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	weeklyKey := "2026-03-31:weekly"
	monthEndKey := "2026-03-31:month_end"
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "weekly", Status: "estimated",
		ActiveKey: &weeklyKey, TotalAssets: "900.0000",
	}).Error; err != nil {
		t.Fatalf("seed weekly snapshot: %v", err)
	}
	monthEnd := snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "month_end", Status: "confirmed",
		ActiveKey: &monthEndKey, TotalAssets: "1000.0000",
	}
	if err := db.Create(&monthEnd).Error; err != nil {
		t.Fatalf("seed month-end snapshot: %v", err)
	}

	result, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		AssetSeries(ctx, repository.SnapshotFilters{})

	if err != nil {
		t.Fatalf("asset series: %v", err)
	}
	if result.Total != 1 {
		t.Fatalf("asset series total = %d, want one point per date", result.Total)
	}
	if result.Items[0].SnapshotID != monthEnd.ID || result.Items[0].TotalAssets != "1000.0000" {
		t.Fatalf("asset series item = %+v, want confirmed month-end snapshot", result.Items[0])
	}
}

func TestMasterDataStatusRejectsUnsupportedValues(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}

	accountService := NewAccountService(
		repository.NewAccountRepository(db),
		repository.NewOwnerRepository(db),
		repository.NewChannelRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)
	if _, err := accountService.SetStatus(ctx, scope.Account.ID, "hidden"); err == nil {
		t.Fatalf("unsupported account status should fail")
	}

	assetService := NewAssetService(repository.NewAssetRepository(db))
	if _, err := assetService.SetStatus(ctx, stock.ID, "hidden"); err == nil {
		t.Fatalf("unsupported asset status should fail")
	}

	holdingService := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)
	if _, err := holdingService.SetStatus(ctx, item.ID, "hidden"); err == nil {
		t.Fatalf("unsupported holding status should fail")
	}
}

func TestManualHoldingCreateAfterConfirmedSetupIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	_, err := service.Create(ctx, HoldingInput{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1", MarketValue: "500.0000",
	})

	if err == nil {
		t.Fatalf("manual holding create after confirmed setup should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "HOLDING_MANUAL_CREATE_LOCKED" {
		t.Fatalf("error = %v, want HOLDING_MANUAL_CREATE_LOCKED", err)
	}
}

func TestHoldingStatusChangeAfterConfirmedSnapshotIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "500.0000")
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	_, err := service.SetStatus(ctx, item.ID, "archived")

	if err == nil {
		t.Fatalf("holding status change after confirmed snapshot should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_LOCKED" {
		t.Fatalf("error = %v, want SNAPSHOT_LOCKED", err)
	}
}

func TestHoldingStatusChangeAfterConfirmedSetupIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", Status: "holding", Source: "manual",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	_, err := service.SetStatus(ctx, item.ID, "archived")

	if err == nil {
		t.Fatalf("holding status change after confirmed setup should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "HOLDING_STATUS_LOCKED" {
		t.Fatalf("error = %v, want HOLDING_STATUS_LOCKED", err)
	}
}

func TestSnapshotInvalidateUnlocksEarlierCapitalFlowMutation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	snapshotItem := seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "1000.0000")
	toAccountID := scope.Account.ID
	txService := NewTransactionService(repository.NewTransactionRepository(db))
	_, err := txService.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-03-15",
	})
	if err == nil {
		t.Fatalf("capital flow before confirmed snapshot should initially be locked")
	}

	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	method := reflect.ValueOf(snapshotService).MethodByName("Invalidate")
	if !method.IsValid() {
		t.Fatalf("SnapshotService should expose Invalidate for unlocking stale confirmed snapshots")
	}
	outputs := method.Call([]reflect.Value{
		reflect.ValueOf(ctx),
		reflect.ValueOf(snapshotItem.ID),
		reflect.ValueOf(SnapshotRebuildInput{Reason: "作废后补录历史流水"}),
	})
	if len(outputs) != 2 {
		t.Fatalf("Invalidate returned %d values, want 2", len(outputs))
	}
	if !outputs[1].IsNil() {
		t.Fatalf("invalidate snapshot: %v", outputs[1].Interface())
	}

	_, err = txService.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "family_trust", ToAccountID: &toAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-03-15",
	})

	if err != nil {
		t.Fatalf("capital flow after invalidating snapshot should be allowed: %v", err)
	}
}

func TestTransactionReviewUpdateDoesNotMakeEstimatedSnapshotStale(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	txService := NewTransactionService(repository.NewTransactionRepository(db))
	txResult, err := txService.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
		Currency: "CNY", ExchangeRate: "1", Amount: "500.0000", Fee: "0.0000", Quantity: stringPtr("5.00000000"), Reason: "initial reason",
	})
	if err != nil {
		t.Fatalf("seed transaction: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	snapshotResult, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	if _, err := txService.UpdateTransaction(ctx, txResult.TransactionID, TransactionUpdateInput{
		Reason: "reviewed reason", Expectation: "复盘预期", RiskNote: "复盘风险", Emotion: "calm", ReviewStatus: "reviewed",
	}); err != nil {
		t.Fatalf("update transaction review metadata: %v", err)
	}

	if _, err := snapshotService.Confirm(ctx, snapshotResult.SnapshotID, SnapshotConfirmInput{Remark: "确认"}); err != nil {
		t.Fatalf("confirm snapshot after non-accounting review update should succeed: %v", err)
	}
}

func TestSetupConfirmWritesInitialEquityAuditLog(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	confirmedAt := time.Now()
	batch := setup.Batch{Name: "mid-year setup", StartYear: 2026, SetupDate: "2026-06-30", Status: "confirmed", ConfirmedAt: &confirmedAt}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	item := setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: scope.Account.ID, CurrentTotalAssets: "1000.0000",
		YTDProfit: "0.0000", YTDExternalIn: "0.0000", YTDExternalOut: "0.0000",
		ConsumeAmount: "0.0000", EffectiveExternalOut: "0.0000", HoldingMarketValueSum: "1000.0000",
		CashBalance: "0.0000", EstimatedBeginningPrincipal: "1000.0000", Status: "active",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}

	if _, err := NewSetupService(repository.NewSetupRepository(db)).Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "100.0000",
		ConfirmRemark:   "initial equity audit",
	}); err != nil {
		t.Fatalf("confirm setup: %v", err)
	}

	var entry equity.LedgerEntry
	if err := db.Where("source = ? AND source_ref_id = ? AND entry_type = ?", "setup_confirm", batch.ID, "initial").
		First(&entry).Error; err != nil {
		t.Fatalf("reload initial equity entry: %v", err)
	}
	if entry.EntryDate != "2026-01-01" {
		t.Fatalf("initial equity entry date = %s, want 2026-01-01", entry.EntryDate)
	}
	var count int64
	if err := db.Model(&auditdomain.Log{}).
		Where("entity_type = ? AND entity_id = ? AND action = ?", "equity_ledger", entry.ID, "equity_initial_created").
		Count(&count).Error; err != nil {
		t.Fatalf("count equity audit logs: %v", err)
	}
	if count != 1 {
		t.Fatalf("initial equity audit log count = %d, want 1", count)
	}
}

func TestMyEquityCapitalFlowsWriteEquityLedgerAuditLogs(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	accountID := scope.Account.ID

	inResult, err := service.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "my_equity", ToAccountID: &accountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-01-05",
		ReasonType: "invest_in", Remark: "my contribution",
	})
	if err != nil {
		t.Fatalf("create my equity contribution: %v", err)
	}
	outResult, err := service.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_out", OwnershipType: "my_equity", FromAccountID: &accountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "40.0000", FlowDate: "2026-01-10",
		ReasonType: "withdraw", Remark: "my withdrawal",
	})
	if err != nil {
		t.Fatalf("create my equity withdrawal: %v", err)
	}

	expected := map[uint64]string{
		inResult.CapitalFlowID:  "equity_contribution_created",
		outResult.CapitalFlowID: "equity_withdrawal_created",
	}
	for flowID, action := range expected {
		var entry equity.LedgerEntry
		if err := db.Where("source = ? AND source_ref_id = ?", "capital_flow", flowID).First(&entry).Error; err != nil {
			t.Fatalf("reload equity entry for flow %d: %v", flowID, err)
		}
		var count int64
		if err := db.Model(&auditdomain.Log{}).
			Where("entity_type = ? AND entity_id = ? AND action = ?", "equity_ledger", entry.ID, action).
			Count(&count).Error; err != nil {
			t.Fatalf("count equity audit logs for flow %d: %v", flowID, err)
		}
		if count != 1 {
			t.Fatalf("equity audit log count for flow %d = %d, want 1 action %s", flowID, count, action)
		}
	}
}

func TestMyEquityCapitalFlowVoidWritesReversalAuditLog(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	accountID := scope.Account.ID
	result, err := service.CreateCapitalFlow(ctx, CapitalFlowInput{
		FlowType: "external_in", OwnershipType: "my_equity", ToAccountID: &accountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-01-05",
		ReasonType: "invest_in", Remark: "my contribution",
	})
	if err != nil {
		t.Fatalf("create my equity contribution: %v", err)
	}

	if _, err := service.VoidCapitalFlow(ctx, result.CapitalFlowID, VoidInput{VoidReason: "duplicate contribution"}); err != nil {
		t.Fatalf("void my equity contribution: %v", err)
	}

	var entry equity.LedgerEntry
	if err := db.Where("source = ? AND source_ref_id = ?", "capital_flow_void", result.CapitalFlowID).First(&entry).Error; err != nil {
		t.Fatalf("reload equity reversal entry: %v", err)
	}
	var count int64
	if err := db.Model(&auditdomain.Log{}).
		Where("entity_type = ? AND entity_id = ? AND action = ?", "equity_ledger", entry.ID, "equity_reversal_created").
		Count(&count).Error; err != nil {
		t.Fatalf("count equity reversal audit logs: %v", err)
	}
	if count != 1 {
		t.Fatalf("equity reversal audit log count = %d, want 1", count)
	}
}

func TestSettlementMutationsWriteEquityLedgerAuditLogs(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedConfirmedSnapshot(t, db, "2026-12-31", "year_end", "1100.0000")
	service := NewSettlementService(repository.NewSettlementRepository(db))

	confirmed, err := service.Confirm(ctx, 2026, SettlementConfirmInput{Remark: "confirm annual settlement"})
	if err != nil {
		t.Fatalf("confirm settlement: %v", err)
	}
	expectedActions := []string{"equity_investment_profit_created", "equity_management_share_created"}
	for _, action := range expectedActions {
		var count int64
		if err := db.Model(&auditdomain.Log{}).
			Joins("JOIN equity_ledger_entries ele ON ele.id = audit_logs.entity_id").
			Where("audit_logs.entity_type = ? AND audit_logs.action = ? AND ele.settlement_id = ?", "equity_ledger", action, confirmed.ID).
			Count(&count).Error; err != nil {
			t.Fatalf("count settlement equity audit logs for %s: %v", action, err)
		}
		if count != 1 {
			t.Fatalf("settlement equity audit log count for %s = %d, want 1", action, count)
		}
	}

	if _, err := service.Adjust(ctx, 2026, SettlementAdjustInput{Amount: "5.0000", Reason: "manual fine tune"}); err != nil {
		t.Fatalf("adjust settlement: %v", err)
	}
	var adjustmentCount int64
	if err := db.Model(&auditdomain.Log{}).
		Joins("JOIN equity_ledger_entries ele ON ele.id = audit_logs.entity_id").
		Where("audit_logs.entity_type = ? AND audit_logs.action = ? AND ele.settlement_id = ?", "equity_ledger", "equity_adjustment_created", confirmed.ID).
		Count(&adjustmentCount).Error; err != nil {
		t.Fatalf("count adjustment equity audit logs: %v", err)
	}
	if adjustmentCount != 1 {
		t.Fatalf("adjustment equity audit log count = %d, want 1", adjustmentCount)
	}

	if _, err := service.Void(ctx, 2026, VoidInput{VoidReason: "rebuild settlement"}); err != nil {
		t.Fatalf("void settlement: %v", err)
	}
	var reversalEntries int64
	if err := db.Model(&equity.LedgerEntry{}).
		Where("settlement_id = ? AND entry_type = ? AND source = ?", confirmed.ID, "reversal", "annual_settlement_void").
		Count(&reversalEntries).Error; err != nil {
		t.Fatalf("count reversal entries: %v", err)
	}
	var reversalAudits int64
	if err := db.Model(&auditdomain.Log{}).
		Joins("JOIN equity_ledger_entries ele ON ele.id = audit_logs.entity_id").
		Where("audit_logs.entity_type = ? AND audit_logs.action = ? AND ele.settlement_id = ? AND ele.entry_type = ?", "equity_ledger", "equity_reversal_created", confirmed.ID, "reversal").
		Count(&reversalAudits).Error; err != nil {
		t.Fatalf("count reversal equity audit logs: %v", err)
	}
	if reversalAudits != reversalEntries || reversalAudits == 0 {
		t.Fatalf("reversal equity audit log count = %d, entries = %d; want one audit per reversal", reversalAudits, reversalEntries)
	}
}

func TestSetupConfirmUsesBeginningPrincipalForInitialEquityValidation(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch := setup.Batch{Name: "mid-year loss setup", StartYear: 2026, SetupDate: "2026-06-30", Status: "draft"}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	item := setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: scope.Account.ID,
		CurrentTotalAssets: "900.0000", YTDProfit: "-100.0000",
		YTDExternalIn: "0.0000", YTDExternalOut: "0.0000", ConsumeAmount: "0.0000",
		EffectiveExternalOut: "0.0000", HoldingMarketValueSum: "0.0000",
		CashBalance: "900.0000", EstimatedBeginningPrincipal: "1000.0000", Status: "active",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}
	service := NewSetupService(repository.NewSetupRepository(db))

	if _, err := service.Confirm(ctx, batch.ID, SetupConfirmInput{
		MyInitialEquity: "950.0000",
		ConfirmRemark:   "initial equity should be compared with beginning principal",
	}); err != nil {
		t.Fatalf("confirm setup with my equity below beginning principal should pass: %v", err)
	}

	report, err := service.Report(ctx, batch.ID)
	if err != nil {
		t.Fatalf("load setup report: %v", err)
	}
	if report.EstimatedBeginningPrincipal != "1000.0000" {
		t.Fatalf("estimated beginning principal = %s, want 1000.0000", report.EstimatedBeginningPrincipal)
	}
	if report.FamilyInitialTrust != "50.0000" {
		t.Fatalf("family initial trust = %s, want beginning principal minus my equity 50.0000", report.FamilyInitialTrust)
	}
}

func TestHoldingCorrectionRecalculatesReturnRateWhenFloatingPNLProvided(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	quantity := "10.00000000"
	cost := "1000.0000"
	floating := "100.0000"
	returnRate := "0.10000000"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1100.0000",
		FloatingPNL: &floating, ReturnRate: &returnRate, Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	correctedFloating := "200.0000"

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
			CorrectionDate: "2026-03-31", Source: "manual", CorrectedFloatingPNL: &correctedFloating,
		}); err != nil {
		t.Fatalf("create holding correction: %v", err)
	}

	var reloaded holding.Holding
	if err := db.First(&reloaded, current.ID).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.ReturnRate == nil || *reloaded.ReturnRate != "0.20000000" {
		t.Fatalf("return rate = %v, want 0.20000000 after corrected floating pnl", reloaded.ReturnRate)
	}
}

func TestBuyingAfterQuantityCorrectionToZeroStartsFromClearedState(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	quantity := "10.00000000"
	cost := "900.0000"
	floating := "100.0000"
	returnRate := "0.11111111"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &quantity, CostAmount: &cost, MarketValue: "1000.0000",
		FloatingPNL: &floating, ReturnRate: &returnRate, Status: "holding", Source: "manual",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	zeroQuantity := "0.00000000"
	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Create(ctx, CorrectionInput{
			CorrectionType: "holding", AccountID: scope.Account.ID, HoldingID: &current.ID, AssetID: &stock.ID,
			CorrectionDate: "2026-03-31", Source: "manual", CorrectedQuantity: &zeroQuantity,
		}); err != nil {
		t.Fatalf("clear holding by quantity correction: %v", err)
	}

	result, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-04-01",
			Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
			Quantity: stringPtr("1.00000000"), Reason: "buy after corrected clear",
		})
	if err != nil {
		t.Fatalf("buy after quantity correction clear: %v", err)
	}
	if result.Holding == nil {
		t.Fatalf("buy result should include holding")
	}
	if result.Holding.MarketValue != "100.0000" {
		t.Fatalf("holding market value after rebuy = %s, want 100.0000 without stale cleared value", result.Holding.MarketValue)
	}
	if result.Holding.CostAmount == nil || *result.Holding.CostAmount != "100.0000" {
		t.Fatalf("holding cost after rebuy = %v, want 100.0000 without stale cleared cost", result.Holding.CostAmount)
	}
}

func TestMonthEndSnapshotMustUseNaturalMonthEndDate(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()

	_, err := NewSnapshotService(repository.NewSnapshotRepository(db)).
		Generate(ctx, SnapshotInput{SnapshotDate: "2026-05-30", SnapshotType: "month_end"})

	if err == nil {
		t.Fatalf("month_end snapshot on non month end should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "MONTH_END_SNAPSHOT_DATE_INVALID" {
		t.Fatalf("error = %v, want MONTH_END_SNAPSHOT_DATE_INVALID", err)
	}

	activeKey := "2026-05-30:month_end"
	item := snapshot.Snapshot{
		SnapshotDate: "2026-05-30", SnapshotType: "month_end", Status: "estimated",
		ActiveKey: &activeKey, TotalAssets: "1000.0000",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed invalid month_end snapshot: %v", err)
	}
	_, err = NewSnapshotService(repository.NewSnapshotRepository(db)).
		Confirm(ctx, item.ID, SnapshotConfirmInput{Remark: "confirm"})
	if err == nil {
		t.Fatalf("confirming non month-end month_end snapshot should fail")
	}
	apiErr, ok = err.(apierrors.APIError)
	if !ok || apiErr.Code != "MONTH_END_SNAPSHOT_DATE_INVALID" {
		t.Fatalf("error = %v, want MONTH_END_SNAPSHOT_DATE_INVALID", err)
	}
}

func TestStatisticsTopHoldingsUseSnapshotHoldings(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	snapshotItem := seedConfirmedSnapshot(t, db, "2026-03-31", "month_end", "1000.0000")
	if err := db.Create(&snapshot.SnapshotHolding{
		SnapshotID: snapshotItem.ID, AccountID: scope.Account.ID, HoldingID: 101, AssetID: stock.ID,
		AccountName: scope.Account.Name, AssetName: stock.Name, AssetClass: stock.AssetClass, SubType: stock.SubType,
		MarketValue: "900.0000", ValuationSource: "manual",
	}).Error; err != nil {
		t.Fatalf("seed snapshot holding: %v", err)
	}
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "5000.0000", Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed changed current holding: %v", err)
	}

	result, err := NewSnapshotService(repository.NewSnapshotRepository(db)).TopHoldings(ctx, 10)
	if err != nil {
		t.Fatalf("load statistics top holdings: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("top holding count = %d, want 1 snapshot row", len(result.Items))
	}
	if result.Items[0].HoldingID != 101 || result.Items[0].MarketValue != "900.0000" || result.Items[0].CurrentWeight != "0.900000" {
		t.Fatalf("top holding = %+v, want snapshot holding 101 with 900.0000 and 0.900000 weight", result.Items[0])
	}
}

func TestSnapshotConfirmRejectsSameTimestampCoveredMutationByAuditWatermark(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	stock := seedStockAsset(t, db)
	if err := db.Create(&holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "1000.0000", Status: "holding", Source: "manual",
	}).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	snapshotService := NewSnapshotService(repository.NewSnapshotRepository(db))
	result, err := snapshotService.Generate(ctx, SnapshotInput{SnapshotDate: "2026-03-31", SnapshotType: "month_end"})
	if err != nil {
		t.Fatalf("generate snapshot: %v", err)
	}
	var generated snapshot.Snapshot
	if err := db.First(&generated, result.SnapshotID).Error; err != nil {
		t.Fatalf("reload generated snapshot: %v", err)
	}
	txResult, err := NewTransactionService(repository.NewTransactionRepository(db)).
		CreateTransaction(ctx, TransactionInput{
			TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
			Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
			Quantity: stringPtr("1.00000000"), Reason: "covered mutation with same timestamp",
		})
	if err != nil {
		t.Fatalf("create covered transaction: %v", err)
	}
	if err := db.Model(&txdomain.Transaction{}).Where("id = ?", txResult.TransactionID).
		Updates(map[string]any{"created_at": generated.CreatedAt, "updated_at": generated.CreatedAt}).Error; err != nil {
		t.Fatalf("move transaction timestamp to snapshot timestamp: %v", err)
	}

	_, err = snapshotService.Confirm(ctx, result.SnapshotID, SnapshotConfirmInput{Remark: "confirm stale snapshot"})

	if err == nil {
		t.Fatalf("confirming snapshot after same-timestamp covered mutation should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "SNAPSHOT_STALE" {
		t.Fatalf("error = %v, want SNAPSHOT_STALE", err)
	}
}

func TestReviewVoidedTransactionIsRejected(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	voidedAt := time.Now()
	item := txdomain.Transaction{
		AccountID: scope.Account.ID, AssetID: stock.ID, TxType: "buy", TxDate: "2026-03-15",
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		ReviewStatus: "pending", Status: "voided", VoidedAt: &voidedAt,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed voided transaction: %v", err)
	}

	_, err := NewDashboardService(repository.NewDashboardRepository(db)).
		ReviewTransaction(ctx, item.ID, TransactionReviewInput{ReviewStatus: "reviewed", ReviewNote: "voided should not be reviewed"})

	if err == nil {
		t.Fatalf("reviewing a voided transaction should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "REVIEW_TRANSACTION_NOT_REVIEWABLE" {
		t.Fatalf("error = %v, want REVIEW_TRANSACTION_NOT_REVIEWABLE", err)
	}
	var noteCount int64
	if err := db.Model(&dashboarddomain.ReviewNote{}).Where("related_transaction_id = ?", item.ID).Count(&noteCount).Error; err != nil {
		t.Fatalf("count review notes: %v", err)
	}
	if noteCount != 0 {
		t.Fatalf("review note count = %d, want 0 for voided transaction", noteCount)
	}
}

func TestMasterDataMutationsWriteAuditLogs(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	ownerService := NewOwnerService(repository.NewOwnerRepository(db))
	ownerItem, err := ownerService.Create(ctx, OwnerInput{Name: "owner audit"})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	if _, err := ownerService.Update(ctx, ownerItem.ID, OwnerInput{Name: "owner audit updated"}); err != nil {
		t.Fatalf("update owner: %v", err)
	}
	if _, err := ownerService.SetEnabled(ctx, ownerItem.ID, false); err != nil {
		t.Fatalf("disable owner: %v", err)
	}
	channelService := NewChannelService(repository.NewChannelRepository(db))
	channelItem, err := channelService.Create(ctx, ChannelInput{Name: "channel audit", ChannelType: "broker"})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := channelService.Update(ctx, channelItem.ID, ChannelInput{Name: "channel audit updated", ChannelType: "broker"}); err != nil {
		t.Fatalf("update channel: %v", err)
	}
	if _, err := channelService.SetEnabled(ctx, channelItem.ID, false); err != nil {
		t.Fatalf("disable channel: %v", err)
	}
	tagService := NewTagService(repository.NewTagRepository(db))
	tagItem, err := tagService.Create(ctx, TagInput{Name: "tag audit", Color: "#123456"})
	if err != nil {
		t.Fatalf("create tag: %v", err)
	}
	if _, err := tagService.Update(ctx, tagItem.ID, TagInput{Name: "tag audit updated", Color: "#654321"}); err != nil {
		t.Fatalf("update tag: %v", err)
	}
	if _, err := tagService.SetEnabled(ctx, tagItem.ID, false); err != nil {
		t.Fatalf("disable tag: %v", err)
	}
	accountService := NewAccountService(
		repository.NewAccountRepository(db),
		repository.NewOwnerRepository(db),
		repository.NewChannelRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)
	accountItem, err := accountService.Create(ctx, AccountInput{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, Name: "account audit",
		AccountType: "brokerage", Currency: "CNY",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := accountService.SetStatus(ctx, accountItem.ID, "disabled"); err != nil {
		t.Fatalf("disable account: %v", err)
	}
	assetService := NewAssetService(repository.NewAssetRepository(db))
	assetItem, err := assetService.Create(ctx, AssetInput{
		Name: "asset audit", Code: fmt.Sprintf("AUDIT%d", time.Now().UnixNano()),
		AssetClass: "fund", SubType: "index", Market: "CN", Currency: "CNY",
	})
	if err != nil {
		t.Fatalf("create asset: %v", err)
	}
	holdingService := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)
	holdingItem, err := holdingService.Create(ctx, HoldingInput{
		AccountID: scope.Account.ID, AssetID: assetItem.ID, Currency: "CNY", ExchangeRate: "1", MarketValue: "500.0000",
	})
	if err != nil {
		t.Fatalf("create holding: %v", err)
	}
	if _, err := holdingService.Update(ctx, holdingItem.ID, HoldingInput{StrategyType: stringPtr("core")}); err != nil {
		t.Fatalf("update holding metadata: %v", err)
	}

	for _, expected := range []struct {
		entityType string
		action     string
	}{
		{"owner", "owner_created"},
		{"owner", "owner_updated"},
		{"owner", "owner_enabled_changed"},
		{"channel", "channel_created"},
		{"channel", "channel_updated"},
		{"channel", "channel_enabled_changed"},
		{"tag", "tag_created"},
		{"tag", "tag_updated"},
		{"tag", "tag_enabled_changed"},
		{"account", "account_created"},
		{"account", "account_status_changed"},
		{"asset", "asset_created"},
		{"holding", "holding_created"},
		{"holding", "holding_metadata_updated"},
	} {
		var count int64
		if err := db.Model(&auditdomain.Log{}).
			Where("entity_type = ? AND action = ?", expected.entityType, expected.action).
			Count(&count).Error; err != nil {
			t.Fatalf("count audit logs: %v", err)
		}
		if count == 0 {
			t.Fatalf("missing audit log %s/%s", expected.entityType, expected.action)
		}
	}
}

func TestOwnerCreateRollsBackWhenAuditLogWriteFails(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	if err := db.Exec(`
CREATE TRIGGER audit_logs_block_insert
BEFORE INSERT ON audit_logs
FOR EACH ROW
BEGIN
	SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'audit blocked';
END`).Error; err != nil {
		t.Fatalf("create audit failure trigger: %v", err)
	}
	service := NewOwnerService(repository.NewOwnerRepository(db))

	_, err := service.Create(ctx, OwnerInput{Name: "rollback audit owner"})

	if err == nil {
		t.Fatalf("create owner should fail when audit log insert fails")
	}
	var count int64
	if err := db.Model(&owner.Owner{}).Where("name = ?", "rollback audit owner").Count(&count).Error; err != nil {
		t.Fatalf("count rollback owner: %v", err)
	}
	if count != 0 {
		t.Fatalf("owner count after audit failure = %d, want 0", count)
	}
}

func TestEquityBalanceReportsSnapshotSourceWhenUsingOlderSnapshot(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	batch, _ := seedConfirmedSetup(t, db, scope.Account.ID)
	if err := db.Create(&equity.LedgerEntry{
		EntryDate: "2026-01-01", EntryType: "initial", Amount: "100.0000",
		Source: "setup_confirm", SourceRefID: &batch.ID, Status: "effective",
	}).Error; err != nil {
		t.Fatalf("seed initial equity entry: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "weekly", Status: "estimated", TotalAssets: "1040.0000",
	}).Error; err != nil {
		t.Fatalf("seed March snapshot: %v", err)
	}

	balance, err := NewSettlementService(repository.NewSettlementRepository(db)).EquityBalance(ctx, "2026-06-30")

	if err != nil {
		t.Fatalf("equity balance: %v", err)
	}
	data, err := json.Marshal(balance)
	if err != nil {
		t.Fatalf("marshal balance: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal balance: %v", err)
	}
	if payload["data_source"] != "snapshot" {
		t.Fatalf("data_source = %v, want snapshot", payload["data_source"])
	}
	if payload["snapshot_date"] != "2026-03-31" {
		t.Fatalf("snapshot_date = %v, want 2026-03-31", payload["snapshot_date"])
	}
}

func TestVoidingFullSellRestoresOriginalClearedHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "0.0000")
	stock := seedStockAsset(t, db)
	qty := "10.00000000"
	cost := "800.0000"
	originalHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &qty, MarketValue: "1000.0000", CostAmount: &cost, Status: "holding", Source: "test",
	}
	if err := db.Create(&originalHolding).Error; err != nil {
		t.Fatalf("seed original holding: %v", err)
	}
	service := NewTransactionService(repository.NewTransactionRepository(db))
	result, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
		Currency: "CNY", ExchangeRate: "1", Amount: "1200.0000", Fee: "0.0000",
		Quantity: stringPtr("10.00000000"), Reason: "full sell",
	})
	if err != nil {
		t.Fatalf("create full sell: %v", err)
	}
	var afterSell holding.Holding
	if err := db.First(&afterSell, originalHolding.ID).Error; err != nil {
		t.Fatalf("reload after sell: %v", err)
	}
	if afterSell.Status != "cleared" {
		t.Fatalf("holding status after full sell = %s, want cleared", afterSell.Status)
	}

	if _, err := service.VoidTransaction(ctx, result.TransactionID, VoidInput{VoidReason: "录错卖出"}); err != nil {
		t.Fatalf("void full sell: %v", err)
	}

	var restored holding.Holding
	if err := db.First(&restored, originalHolding.ID).Error; err != nil {
		t.Fatalf("reload restored holding: %v", err)
	}
	if restored.Status != "holding" {
		t.Fatalf("restored original holding status = %s, want holding", restored.Status)
	}
	if restored.Quantity == nil || *restored.Quantity != "10.00000000" {
		t.Fatalf("restored original quantity = %v, want 10.00000000", restored.Quantity)
	}
	if restored.MarketValue != "1000.0000" {
		t.Fatalf("restored original market value = %s, want 1000.0000", restored.MarketValue)
	}
	var holdingCount int64
	if err := db.Model(&holding.Holding{}).Where("account_id = ? AND asset_id = ?", scope.Account.ID, stock.ID).Count(&holdingCount).Error; err != nil {
		t.Fatalf("count holdings: %v", err)
	}
	if holdingCount != 1 {
		t.Fatalf("holding count after void full sell = %d, want 1", holdingCount)
	}
}

func TestBuyAfterClearedHoldingRevivesOriginalHolding(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "0.0000")
	stock := seedStockAsset(t, db)
	qty := "10.00000000"
	cost := "800.0000"
	originalHolding := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &qty, MarketValue: "1000.0000", CostAmount: &cost, Status: "holding", Source: "test",
	}
	if err := db.Create(&originalHolding).Error; err != nil {
		t.Fatalf("seed original holding: %v", err)
	}
	service := NewTransactionService(repository.NewTransactionRepository(db))
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-03-15",
		Currency: "CNY", ExchangeRate: "1", Amount: "1200.0000", Fee: "0.0000",
		Quantity: stringPtr("10.00000000"), Reason: "full sell",
	}); err != nil {
		t.Fatalf("create full sell: %v", err)
	}

	buyResult, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-04-01",
		Currency: "CNY", ExchangeRate: "1", Amount: "600.0000", Fee: "0.0000",
		Quantity: stringPtr("5.00000000"), Reason: "buy again",
	})

	if err != nil {
		t.Fatalf("create buy after cleared holding: %v", err)
	}
	if buyResult.HoldingID == nil || *buyResult.HoldingID != originalHolding.ID {
		t.Fatalf("buy holding id = %v, want original holding %d", buyResult.HoldingID, originalHolding.ID)
	}
	var reloaded holding.Holding
	if err := db.First(&reloaded, originalHolding.ID).Error; err != nil {
		t.Fatalf("reload original holding: %v", err)
	}
	if reloaded.Status != "holding" {
		t.Fatalf("reloaded status = %s, want holding", reloaded.Status)
	}
	if reloaded.Quantity == nil || *reloaded.Quantity != "5.00000000" {
		t.Fatalf("reloaded quantity = %v, want 5.00000000", reloaded.Quantity)
	}
	if reloaded.MarketValue != "600.0000" {
		t.Fatalf("reloaded market value = %s, want 600.0000", reloaded.MarketValue)
	}
	var holdingCount int64
	if err := db.Model(&holding.Holding{}).Where("account_id = ? AND asset_id = ?", scope.Account.ID, stock.ID).Count(&holdingCount).Error; err != nil {
		t.Fatalf("count holdings: %v", err)
	}
	if holdingCount != 1 {
		t.Fatalf("holding count after buy again = %d, want 1", holdingCount)
	}
}

func TestAccountCreateRollsBackWhenAuditLogWriteFails(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	if err := db.Exec(`
CREATE TRIGGER audit_logs_block_insert
BEFORE INSERT ON audit_logs
FOR EACH ROW
BEGIN
	SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'audit blocked';
END`).Error; err != nil {
		t.Fatalf("create audit failure trigger: %v", err)
	}
	service := NewAccountService(
		repository.NewAccountRepository(db),
		repository.NewOwnerRepository(db),
		repository.NewChannelRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)

	_, err := service.Create(ctx, AccountInput{
		OwnerID: scope.Owner.ID, ChannelID: scope.Channel.ID, Name: "rollback audit account",
		AccountType: "brokerage", Currency: "CNY",
	})

	if err == nil {
		t.Fatalf("create account should fail when audit log insert fails")
	}
	var count int64
	if err := db.Model(&account.Account{}).Where("name = ?", "rollback audit account").Count(&count).Error; err != nil {
		t.Fatalf("count rollback account: %v", err)
	}
	if count != 0 {
		t.Fatalf("account count after audit failure = %d, want 0", count)
	}
}

func TestAccountIdentityUpdateAfterBusinessReferenceIsAllowedAndAudited(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	ownerItem := owner.Owner{Name: "new owner", Enabled: true}
	if err := db.Create(&ownerItem).Error; err != nil {
		t.Fatalf("seed new owner: %v", err)
	}
	channelItem := channel.Channel{Name: "new channel", ChannelType: "broker", Enabled: true}
	if err := db.Create(&channelItem).Error; err != nil {
		t.Fatalf("seed new channel: %v", err)
	}
	service := NewAccountService(
		repository.NewAccountRepository(db),
		repository.NewOwnerRepository(db),
		repository.NewChannelRepository(db),
		repository.NewAssetRepository(db),
		repository.NewHoldingRepository(db),
	)

	updated, err := service.Update(ctx, scope.Account.ID, AccountInput{
		OwnerID: ownerItem.ID, ChannelID: channelItem.ID, Name: scope.Account.Name,
		AccountType: scope.Account.AccountType, Currency: scope.Account.Currency,
	})
	if err != nil {
		t.Fatalf("account identity update after setup reference should be allowed: %v", err)
	}
	if updated.OwnerID != ownerItem.ID || updated.ChannelID != channelItem.ID {
		t.Fatalf("updated identity = owner %d channel %d, want owner %d channel %d", updated.OwnerID, updated.ChannelID, ownerItem.ID, channelItem.ID)
	}

	var count int64
	if err := db.Model(&auditdomain.Log{}).
		Where("entity_type = ? AND entity_id = ? AND action = ?", "account", scope.Account.ID, "account_updated").
		Count(&count).Error; err != nil {
		t.Fatalf("count account update audit: %v", err)
	}
	if count != 1 {
		t.Fatalf("account update audit count = %d, want 1", count)
	}
}

func TestHoldingUpdateWithOnlyTagsPreservesStrategyType(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", StrategyType: "long_term", Status: "holding", Source: "test",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	updated, err := service.Update(ctx, item.ID, HoldingInput{TagIDs: []uint64{1, 2}})

	if err != nil {
		t.Fatalf("update holding tags: %v", err)
	}
	if updated.StrategyType != "long_term" {
		t.Fatalf("strategy type = %q, want long_term", updated.StrategyType)
	}
}

func TestHoldingUpdateCanExplicitlyClearStrategyType(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	stock := seedStockAsset(t, db)
	item := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		MarketValue: "500.0000", StrategyType: "long_term", Status: "holding", Source: "test",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed holding: %v", err)
	}
	service := NewHoldingService(
		repository.NewHoldingRepository(db),
		repository.NewAccountRepository(db),
		repository.NewAssetRepository(db),
		repository.NewTagRepository(db),
	)

	updated, err := service.Update(ctx, item.ID, HoldingInput{StrategyType: stringPtr("")})

	if err != nil {
		t.Fatalf("clear holding strategy: %v", err)
	}
	if updated.StrategyType != "" {
		t.Fatalf("strategy type = %q, want empty", updated.StrategyType)
	}
}

func TestVoidEarlierBuyReplaysLaterTransactionsAndCash(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	setupItem.CashBalance = "1000.0000"
	if err := db.Save(&setupItem).Error; err != nil {
		t.Fatalf("seed setup cash anchor: %v", err)
	}
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	stock := seedStockAsset(t, db)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	first, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-02",
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		Quantity: stringPtr("1.00000000"), Reason: "first buy",
	})
	if err != nil {
		t.Fatalf("create first buy: %v", err)
	}
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-03",
		Currency: "CNY", ExchangeRate: "1", Amount: "200.0000", Fee: "0.0000",
		Quantity: stringPtr("2.00000000"), Reason: "second buy",
	}); err != nil {
		t.Fatalf("create second buy: %v", err)
	}

	if _, err := service.VoidTransaction(ctx, first.TransactionID, VoidInput{VoidReason: "first buy duplicated"}); err != nil {
		t.Fatalf("void earlier buy should replay later transaction: %v", err)
	}

	var reloaded holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, stock.ID, "holding").
		First(&reloaded).Error; err != nil {
		t.Fatalf("reload holding: %v", err)
	}
	if reloaded.Quantity == nil || *reloaded.Quantity != "2.00000000" {
		t.Fatalf("holding quantity = %v, want 2.00000000", reloaded.Quantity)
	}
	if reloaded.MarketValue != "200.0000" {
		t.Fatalf("holding market value = %s, want 200.0000", reloaded.MarketValue)
	}
	if reloaded.CostAmount == nil || *reloaded.CostAmount != "200.0000" {
		t.Fatalf("holding cost amount = %v, want 200.0000", reloaded.CostAmount)
	}
	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash: %v", err)
	}
	if cash.MarketValue != "800.0000" {
		t.Fatalf("cash market value = %s, want 800.0000", cash.MarketValue)
	}
}

func TestSellUsesHIFOCostLotsForRemainingCostAndRealizedPNL(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	setupItem.CashBalance = "20000.0000"
	if err := db.Save(&setupItem).Error; err != nil {
		t.Fatalf("seed setup cash anchor: %v", err)
	}
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "20000.0000")
	stock := seedStockAsset(t, db)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	firstBuy, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-02",
		Currency: "CNY", ExchangeRate: "1", Amount: "3000.0000", Fee: "0.0000",
		Quantity: stringPtr("300.00000000"), Price: stringPtr("10.00000000"), Reason: "first buy",
	})
	if err != nil {
		t.Fatalf("create first buy: %v", err)
	}
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-03",
		Currency: "CNY", ExchangeRate: "1", Amount: "4000.0000", Fee: "0.0000",
		Quantity: stringPtr("200.00000000"), Price: stringPtr("20.00000000"), Reason: "second buy",
	}); err != nil {
		t.Fatalf("create second buy: %v", err)
	}
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-04",
		Currency: "CNY", ExchangeRate: "1", Amount: "3000.0000", Fee: "0.0000",
		Quantity: stringPtr("100.00000000"), Price: stringPtr("30.00000000"), Reason: "third buy",
	}); err != nil {
		t.Fatalf("create third buy: %v", err)
	}

	sell, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-05",
		Currency: "CNY", ExchangeRate: "1", Amount: "8000.0000", Fee: "0.0000",
		Quantity: stringPtr("200.00000000"), Price: stringPtr("40.00000000"), Reason: "sell high cost lots first",
	})

	if err != nil {
		t.Fatalf("create sell: %v", err)
	}
	if sell.Holding == nil {
		t.Fatalf("sell result holding is nil")
	}
	if sell.Holding.CostAmount == nil || *sell.Holding.CostAmount != "5000.0000" {
		t.Fatalf("remaining holding cost = %v, want 5000.0000 after consuming 100@30 and 100@20", sell.Holding.CostAmount)
	}
	var sellTx txdomain.Transaction
	if err := db.First(&sellTx, sell.TransactionID).Error; err != nil {
		t.Fatalf("reload sell transaction: %v", err)
	}
	if sellTx.CostAmount == nil || *sellTx.CostAmount != "5000.0000" {
		t.Fatalf("sell cost amount = %v, want 5000.0000", sellTx.CostAmount)
	}
	if sellTx.RealizedPNL == nil || *sellTx.RealizedPNL != "3000.0000" {
		t.Fatalf("sell realized pnl = %v, want 3000.0000", sellTx.RealizedPNL)
	}

	if _, err := service.VoidTransaction(ctx, firstBuy.TransactionID, VoidInput{VoidReason: "first buy duplicated"}); err != nil {
		t.Fatalf("void first buy should replay later buy/sell with HIFO: %v", err)
	}
	var reloaded holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, stock.ID, "holding").
		First(&reloaded).Error; err != nil {
		t.Fatalf("reload holding after replay: %v", err)
	}
	if reloaded.CostAmount == nil || *reloaded.CostAmount != "2000.0000" {
		t.Fatalf("replayed remaining cost = %v, want 2000.0000 after voiding first buy and consuming HIFO lots", reloaded.CostAmount)
	}
}

func TestVoidEarlierBuyRejectsWhenLaterSellWouldBecomeInvalid(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	_, setupItem := seedConfirmedSetup(t, db, scope.Account.ID)
	setupItem.CashBalance = "1000.0000"
	if err := db.Save(&setupItem).Error; err != nil {
		t.Fatalf("seed setup cash anchor: %v", err)
	}
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "1000.0000")
	stock := seedStockAsset(t, db)
	service := NewTransactionService(repository.NewTransactionRepository(db))
	buy, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "buy", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-02",
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", Fee: "0.0000",
		Quantity: stringPtr("1.00000000"), Reason: "first buy",
	})
	if err != nil {
		t.Fatalf("create buy: %v", err)
	}
	if _, err := service.CreateTransaction(ctx, TransactionInput{
		TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-03",
		Currency: "CNY", ExchangeRate: "1", Amount: "120.0000", Fee: "0.0000",
		Quantity: stringPtr("1.00000000"), Reason: "sell after buy",
	}); err != nil {
		t.Fatalf("create later sell: %v", err)
	}

	_, err = service.VoidTransaction(ctx, buy.TransactionID, VoidInput{VoidReason: "remove buy"})

	if err == nil {
		t.Fatalf("voiding buy that later sell depends on should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "TX_REPLAY_INVALID" {
		t.Fatalf("error = %v, want TX_REPLAY_INVALID", err)
	}
	var reloaded txdomain.Transaction
	if err := db.First(&reloaded, buy.TransactionID).Error; err != nil {
		t.Fatalf("reload buy: %v", err)
	}
	if reloaded.Status != "normal" {
		t.Fatalf("buy status = %s, want normal after rejected void", reloaded.Status)
	}
	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash: %v", err)
	}
	if cash.MarketValue != "1020.0000" {
		t.Fatalf("cash market value = %s, want unchanged 1020.0000 after rejected void", cash.MarketValue)
	}
}

func TestVoidHoldingCorrectionRejectsWhenLaterSellWouldBecomeInvalid(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedConfirmedSetup(t, db, scope.Account.ID)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "0.0000")
	stock := seedStockAsset(t, db)
	beforeQty := "0.00000000"
	beforeCost := "0.0000"
	before := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &beforeQty, MarketValue: "0.0000", CostAmount: &beforeCost, Status: "cleared", Source: "test",
	}
	afterQty := "5.00000000"
	afterCost := "500.0000"
	current := holding.Holding{
		AccountID: scope.Account.ID, AssetID: stock.ID, Currency: "CNY", ExchangeRate: "1",
		Quantity: &afterQty, MarketValue: "500.0000", CostAmount: &afterCost, Status: "holding", Source: "test",
	}
	if err := db.Create(&current).Error; err != nil {
		t.Fatalf("seed corrected holding: %v", err)
	}
	assetID := stock.ID
	correctionItem := correctiondomain.Correction{
		CorrectionType: "holding", AccountID: scope.Account.ID, AssetID: &assetID, HoldingID: &current.ID,
		CorrectionDate: "2026-01-02", Source: "manual", BeforeJSON: mustHoldingJSON(t, before),
		AfterJSON: mustHoldingJSON(t, current), DiffJSON: "{}", Status: "effective",
	}
	if err := db.Create(&correctionItem).Error; err != nil {
		t.Fatalf("seed holding correction: %v", err)
	}
	if _, err := NewTransactionService(repository.NewTransactionRepository(db)).CreateTransaction(ctx, TransactionInput{
		TxType: "sell", AccountID: scope.Account.ID, AssetID: stock.ID, TxDate: "2026-01-03",
		Currency: "CNY", ExchangeRate: "1", Amount: "600.0000", Fee: "0.0000",
		Quantity: stringPtr("5.00000000"), Reason: "sell corrected holding",
	}); err != nil {
		t.Fatalf("create sell: %v", err)
	}

	_, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, correctionItem.ID, VoidInput{VoidReason: "remove correction"})

	if err == nil {
		t.Fatalf("voiding holding correction that later sell depends on should fail")
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok || apiErr.Code != "TX_REPLAY_INVALID" {
		t.Fatalf("error = %v, want TX_REPLAY_INVALID", err)
	}
	var reloaded correctiondomain.Correction
	if err := db.First(&reloaded, correctionItem.ID).Error; err != nil {
		t.Fatalf("reload correction: %v", err)
	}
	if reloaded.Status != "effective" {
		t.Fatalf("correction status = %s, want effective after rejected void", reloaded.Status)
	}
}

func TestVoidAccountCorrectionWithoutCapitalFlowAnchorReplaysSameDayFlows(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	scope := seedAccountScope(t, db)
	seedCashHolding(t, db, scope.Account.ID, scope.CashAsset.ID, "900.0000")
	beforeState := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "1000.0000", CalculatedTotalAssets: "1000.0000"}
	afterState := accountCorrectionState{AccountID: scope.Account.ID, CashBalance: "900.0000", CalculatedTotalAssets: "900.0000"}
	correctionItem := correctiondomain.Correction{
		CorrectionType: "account", AccountID: scope.Account.ID, CorrectionDate: "2026-01-02",
		Source: "manual", BeforeJSON: mustAccountStateJSON(t, beforeState), AfterJSON: mustAccountStateJSON(t, afterState),
		DiffJSON: "{}", Status: "effective", AdjustmentType: "cash_balance",
	}
	if err := db.Create(&correctionItem).Error; err != nil {
		t.Fatalf("seed historical account correction: %v", err)
	}
	fromAccountID := scope.Account.ID
	if err := db.Create(&txdomain.CapitalFlow{
		FlowType: "external_out", OwnershipType: "family_trust", FromAccountID: &fromAccountID,
		Currency: "CNY", ExchangeRate: "1", Amount: "100.0000", FlowDate: "2026-01-02",
		ReasonType: "consume", Status: "normal",
	}).Error; err != nil {
		t.Fatalf("seed same-day capital flow: %v", err)
	}

	if _, err := NewCorrectionService(repository.NewCorrectionRepository(db)).
		Void(ctx, correctionItem.ID, VoidInput{VoidReason: "remove historical correction"}); err != nil {
		t.Fatalf("void account correction: %v", err)
	}

	var cash holding.Holding
	if err := db.Where("account_id = ? AND asset_id = ? AND status = ?", scope.Account.ID, scope.CashAsset.ID, "holding").
		First(&cash).Error; err != nil {
		t.Fatalf("reload cash: %v", err)
	}
	if cash.MarketValue != "900.0000" {
		t.Fatalf("cash market value = %s, want before cash 1000 minus same-day flow 100", cash.MarketValue)
	}
}

type accountScope struct {
	Owner     owner.Owner
	Channel   channel.Channel
	Account   account.Account
	CashAsset asset.Asset
}

func newCrossModuleTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	adminDSN := os.Getenv("TEST_MYSQL_ADMIN_DSN")
	if adminDSN == "" {
		adminDSN = "root:myfinance_root@tcp(127.0.0.1:3306)/?parseTime=true&loc=Local"
	}
	admin, err := gorm.Open(mysql.Open(adminDSN), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect mysql admin: %v", err)
	}
	dbName := fmt.Sprintf("finance_app_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE `" + dbName + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci").Error; err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		_ = admin.Exec("DROP DATABASE `" + dbName + "`").Error
		sqlDB, _ := admin.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	})

	testDSN := os.Getenv("TEST_MYSQL_DSN_PREFIX")
	if testDSN == "" {
		testDSN = "root:myfinance_root@tcp(127.0.0.1:3306)/"
	}
	db, err := gorm.Open(mysql.Open(testDSN+dbName+"?parseTime=true&loc=Local"), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect mysql test database: %v", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate test database: %v", err)
	}
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func seedAccountScope(t *testing.T, db *gorm.DB) accountScope {
	t.Helper()
	ownerItem := owner.Owner{Name: "owner", Enabled: true}
	channelItem := channel.Channel{Name: "channel", ChannelType: "broker", Enabled: true}
	if err := db.Create(&ownerItem).Error; err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	if err := db.Create(&channelItem).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	accountItem := account.Account{OwnerID: ownerItem.ID, ChannelID: channelItem.ID, Name: "account", AccountType: "brokerage", Currency: "CNY", Status: "normal"}
	if err := db.Create(&accountItem).Error; err != nil {
		t.Fatalf("seed account: %v", err)
	}
	code := "CASH"
	cashAsset := asset.Asset{Name: "Cash", Code: &code, AssetClass: "cash", SubType: "cash", Market: "system", Currency: "CNY", Status: "normal"}
	if err := db.Create(&cashAsset).Error; err != nil {
		t.Fatalf("seed cash asset: %v", err)
	}
	return accountScope{Owner: ownerItem, Channel: channelItem, Account: accountItem, CashAsset: cashAsset}
}

func seedCashHolding(t *testing.T, db *gorm.DB, accountID uint64, cashAssetID uint64, value string) holding.Holding {
	t.Helper()
	item := holding.Holding{AccountID: accountID, AssetID: cashAssetID, Currency: "CNY", ExchangeRate: "1", MarketValue: value, Status: "holding", Source: "test_cash"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed cash holding: %v", err)
	}
	return item
}

func seedStockAsset(t *testing.T, db *gorm.DB) asset.Asset {
	t.Helper()
	code := fmt.Sprintf("STOCK%d", time.Now().UnixNano())
	item := asset.Asset{Name: "Stock", Code: &code, AssetClass: "stock", SubType: "stock", Market: "CN", Currency: "CNY", Status: "normal"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed stock asset: %v", err)
	}
	return item
}

func seedConfirmedSettlementWithEquityEntries(t *testing.T, db *gorm.DB, year int, endingSnapshotID uint64, investmentProfit string, managementShare string) settlementdomain.AnnualSettlement {
	t.Helper()
	confirmedAt := time.Now()
	item := settlementdomain.AnnualSettlement{
		Year: year, Status: "confirmed", BaseReturnRate: "0.04000000", ShareRatio: "0.60000000",
		EndingSnapshotID: endingSnapshotID, BeginningTotalAssets: "1000.0000", EndingTotalAssets: "1100.0000",
		WeightedPrincipal: "1000.0000", AnnualProfit: "100.0000", MyWeightedPrincipal: "100.0000",
		MyInvestmentProfit: investmentProfit, FamilyWeightedPrincipal: "900.0000", FamilyProfit: "90.0000",
		FamilyBaseProfit: "36.0000", ExcessProfit: "54.0000", MyManagementShare: managementShare,
		DistanceToThreshold: "0.0000", ConfirmedAt: &confirmedAt,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed confirmed settlement: %v", err)
	}
	entries := []equity.LedgerEntry{
		{EntryDate: fmt.Sprintf("%04d-12-31", year), EntryType: "investment_profit", Amount: investmentProfit, SettlementID: &item.ID, Status: "effective", Source: "annual_settlement_investment_profit", SourceRefID: &item.ID},
	}
	if managementShare != "0.0000" {
		entries = append(entries, equity.LedgerEntry{EntryDate: fmt.Sprintf("%04d-12-31", year), EntryType: "management_share", Amount: managementShare, SettlementID: &item.ID, Status: "effective", Source: "annual_settlement_management_share", SourceRefID: &item.ID})
	}
	for index := range entries {
		if err := db.Create(&entries[index]).Error; err != nil {
			t.Fatalf("seed settlement equity entry: %v", err)
		}
	}
	return item
}

func seedConfirmedSnapshot(t *testing.T, db *gorm.DB, snapshotDate string, snapshotType string, totalAssets string) snapshot.Snapshot {
	t.Helper()
	activeKey := snapshotDate + ":" + snapshotType
	confirmedAt := time.Now()
	item := snapshot.Snapshot{
		SnapshotDate: snapshotDate, SnapshotType: snapshotType, Status: "confirmed",
		ActiveKey: &activeKey, TotalAssets: totalAssets, ConfirmedAt: &confirmedAt,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed confirmed snapshot: %v", err)
	}
	return item
}

func mustAccountStateJSON(t *testing.T, state accountCorrectionState) string {
	t.Helper()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal account correction state: %v", err)
	}
	return string(data)
}

func mustHoldingJSON(t *testing.T, item holding.Holding) string {
	t.Helper()
	data, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("marshal holding state: %v", err)
	}
	return string(data)
}

func seedConfirmedSetup(t *testing.T, db *gorm.DB, accountID uint64) (setup.Batch, setup.AccountItem) {
	t.Helper()
	confirmedAt := time.Now()
	batch := setup.Batch{Name: "initial", StartYear: 2026, SetupDate: "2026-01-01", Status: "confirmed", ConfirmedAt: &confirmedAt}
	if err := db.Create(&batch).Error; err != nil {
		t.Fatalf("seed setup batch: %v", err)
	}
	item := setup.AccountItem{
		SetupBatchID: batch.ID, AccountID: accountID, CurrentTotalAssets: "1000.0000",
		YTDProfit: "0.0000", YTDExternalIn: "0.0000", YTDExternalOut: "0.0000",
		ConsumeAmount: "0.0000", EffectiveExternalOut: "0.0000", HoldingMarketValueSum: "1000.0000",
		CashBalance: "0.0000", EstimatedBeginningPrincipal: "1000.0000", Status: "active",
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed setup account item: %v", err)
	}
	return batch, item
}

func stringPtr(value string) *string {
	return &value
}
