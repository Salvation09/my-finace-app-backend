package application

import (
	"context"
	"fmt"
	"sort"

	"my-finace-app-backend/internal/domain/holding"
	txdomain "my-finace-app-backend/internal/domain/transaction"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type HoldingCostLotView struct {
	ID                string `json:"id"`
	Source            string `json:"source"`
	SourceLabel       string `json:"source_label"`
	Date              string `json:"date"`
	OriginalQuantity  string `json:"original_quantity"`
	RemainingQuantity string `json:"remaining_quantity"`
	RemainingCost     string `json:"remaining_cost"`
	UnitCost          string `json:"unit_cost"`
	CurrentPrice      string `json:"current_price"`
	CurrentValue      string `json:"current_value"`
	UnrealizedPNL     string `json:"unrealized_pnl"`
	ReturnRate        string `json:"return_rate"`
	SellPriority      int    `json:"sell_priority"`
}

type HoldingPerformanceView struct {
	HoldingID            uint64               `json:"holding_id"`
	UnrealizedPNL        string               `json:"unrealized_pnl"`
	RealizedPNL          string               `json:"realized_pnl"`
	DividendIncome       string               `json:"dividend_income"`
	FeeAmount            string               `json:"fee_amount"`
	CumulativeReturn     string               `json:"cumulative_return"`
	CumulativeReturnRate string               `json:"cumulative_return_rate"`
	InvestedBasis        string               `json:"invested_basis"`
	DataSource           string               `json:"data_source"`
	CostLots             []HoldingCostLotView `json:"cost_lots"`
}

func (s HoldingService) Performance(ctx context.Context, id uint64) (HoldingPerformanceView, error) {
	item, err := s.holdings.Get(ctx, id)
	if err != nil {
		return HoldingPerformanceView{}, mapRepositoryError(err, "HOLDING_NOT_FOUND", "持仓不存在")
	}
	if s.transactions.IsZero() {
		return HoldingPerformanceView{}, apierrors.New("HOLDING_PERFORMANCE_UNAVAILABLE", "持仓收益权威接口未配置")
	}
	lots, err := TransactionService{transactions: s.transactions}.currentHoldingCostLots(ctx, s.transactions, item)
	if err != nil {
		return HoldingPerformanceView{}, err
	}
	transactions, err := s.transactions.ListTransactions(ctx, repositoryTransactionFilterForHolding(item))
	if err != nil {
		return HoldingPerformanceView{}, err
	}
	return buildHoldingPerformanceView(item, transactions, lots), nil
}

func repositoryTransactionFilterForHolding(item holding.Holding) repository.TransactionFilters {
	return repository.TransactionFilters{
		AccountID: fmt.Sprintf("%d", item.AccountID),
		AssetID:   fmt.Sprintf("%d", item.AssetID),
		HoldingID: fmt.Sprintf("%d", item.ID),
		Status:    "normal",
	}
}

func buildHoldingPerformanceView(item holding.Holding, transactions []txdomain.Transaction, lots []holdingCostLot) HoldingPerformanceView {
	unrealized := optionalDecimal(item.FloatingPNL)
	if item.FloatingPNL == nil {
		unrealized = mustDecimal(item.MarketValue).Sub(optionalDecimal(item.CostAmount))
	}
	realized := decimal.Zero
	dividendIncome := decimal.Zero
	feeAmount := decimal.Zero
	soldCost := decimal.Zero

	for _, txItem := range transactions {
		if txItem.Status == "voided" {
			continue
		}
		amount := mustDecimal(txItem.Amount)
		fee := mustDecimal(txItem.Fee)
		switch txItem.TxType {
		case "sell":
			realized = realized.Add(optionalDecimal(txItem.RealizedPNL))
			soldCost = soldCost.Add(optionalDecimal(txItem.CostAmount))
			feeAmount = feeAmount.Add(fee)
		case "dividend":
			feeAmount = feeAmount.Add(fee)
			if !isShareChangingDividendType(txItem.DividendType) {
				dividendIncome = dividendIncome.Add(amount)
			}
		case "interest":
			dividendIncome = dividendIncome.Add(amount)
			feeAmount = feeAmount.Add(fee)
		case "fee":
			if amount.IsPositive() {
				feeAmount = feeAmount.Add(amount)
			} else {
				feeAmount = feeAmount.Add(fee)
			}
		default:
			feeAmount = feeAmount.Add(fee)
		}
	}

	cumulative := unrealized.Add(realized).Add(dividendIncome)
	investedBasis := optionalDecimal(item.CostAmount).Add(soldCost)
	rate := ""
	if investedBasis.IsPositive() {
		rate = cumulative.Div(investedBasis).StringFixed(8)
	}

	return HoldingPerformanceView{
		HoldingID:            item.ID,
		UnrealizedPNL:        unrealized.StringFixed(4),
		RealizedPNL:          realized.StringFixed(4),
		DividendIncome:       dividendIncome.StringFixed(4),
		FeeAmount:            feeAmount.StringFixed(4),
		CumulativeReturn:     cumulative.StringFixed(4),
		CumulativeReturnRate: rate,
		InvestedBasis:        investedBasis.StringFixed(4),
		DataSource:           "backend_authoritative",
		CostLots:             buildHoldingCostLotViews(item, lots),
	}
}

func buildHoldingCostLotViews(item holding.Holding, lots []holdingCostLot) []HoldingCostLotView {
	ordered := append([]holdingCostLot(nil), lots...)
	sort.SliceStable(ordered, func(i, j int) bool {
		leftPriority := costLotPriority(ordered[i].Source)
		rightPriority := costLotPriority(ordered[j].Source)
		if leftPriority != rightPriority {
			return leftPriority < rightPriority
		}
		leftUnit := decimal.Zero
		if ordered[i].Quantity.IsPositive() {
			leftUnit = ordered[i].Cost.Div(ordered[i].Quantity)
		}
		rightUnit := decimal.Zero
		if ordered[j].Quantity.IsPositive() {
			rightUnit = ordered[j].Cost.Div(ordered[j].Quantity)
		}
		if !leftUnit.Equal(rightUnit) {
			return leftUnit.GreaterThan(rightUnit)
		}
		return ordered[i].Sequence < ordered[j].Sequence
	})

	currentPrice := holdingCurrentPrice(item)
	result := make([]HoldingCostLotView, 0, len(ordered))
	for index, lot := range ordered {
		if !lot.Quantity.IsPositive() || !lot.Cost.IsPositive() {
			continue
		}
		unitCost := lot.Cost.Div(lot.Quantity)
		currentValue := currentPrice.Mul(lot.Quantity)
		unrealized := currentValue.Sub(lot.Cost)
		returnRate := ""
		if lot.Cost.IsPositive() {
			returnRate = unrealized.Div(lot.Cost).StringFixed(8)
		}
		result = append(result, HoldingCostLotView{
			ID:                holdingCostLotID(lot),
			Source:            lot.Source,
			SourceLabel:       holdingCostLotSourceLabel(lot.Source),
			Date:              defaultString(lot.Date, "-"),
			OriginalQuantity:  lot.OriginalQuantity.StringFixed(8),
			RemainingQuantity: lot.Quantity.StringFixed(8),
			RemainingCost:     lot.Cost.StringFixed(4),
			UnitCost:          unitCost.StringFixed(8),
			CurrentPrice:      currentPrice.StringFixed(8),
			CurrentValue:      currentValue.StringFixed(4),
			UnrealizedPNL:     unrealized.StringFixed(4),
			ReturnRate:        returnRate,
			SellPriority:      index + 1,
		})
	}
	return result
}

func holdingCurrentPrice(item holding.Holding) decimal.Decimal {
	if item.LatestPrice != nil && optionalDecimal(item.LatestPrice).IsPositive() {
		return optionalDecimal(item.LatestPrice)
	}
	qty := optionalDecimal(item.Quantity)
	if qty.IsPositive() {
		return mustDecimal(item.MarketValue).Div(qty)
	}
	return decimal.Zero
}

func holdingCostLotID(lot holdingCostLot) string {
	if lot.TransactionID > 0 {
		return fmt.Sprintf("tx-%d", lot.TransactionID)
	}
	return fmt.Sprintf("base-%d", lot.Sequence)
}

func holdingCostLotSourceLabel(source string) string {
	switch source {
	case "setup_initial":
		return "初始化"
	case "buy":
		return "主动买入"
	case "dividend_reinvest":
		return "分红再投"
	case "dividend_share_increase":
		return "直接增加份额"
	case "fallback_average":
		return "成本校准"
	case "transaction_rebuild":
		return "交易重建"
	default:
		return "当前持仓"
	}
}
