package application

import (
	"my-finace-app-backend/internal/domain/holding"

	"github.com/shopspring/decimal"
)

func fillMissingHoldingAccountingFields(item *holding.Holding) {
	fillMissingNativeFloatingPNL(item)
	fillMissingFloatingPNL(item)
	item.ReturnRate = holding.CalculateReturnRate(item.CostAmount, item.FloatingPNL)
	fillMissingLatestPrice(item)
}

func updateFloatingAndReturn(item *holding.Holding) {
	updateNativeFloatingPNL(item)
	updateFloatingPNL(item)
	item.ReturnRate = holding.CalculateReturnRate(item.CostAmount, item.FloatingPNL)
	fillMissingLatestPrice(item)
}

func setTransactionLatestPrice(item *holding.Holding, price *string) {
	item.LatestPrice = price
}

func fillMissingNativeFloatingPNL(item *holding.Holding) {
	if item.FloatingPNLNative != nil || item.MarketValueNative == nil || item.CostAmountNative == nil {
		return
	}
	updateNativeFloatingPNL(item)
}

func updateNativeFloatingPNL(item *holding.Holding) {
	if item.MarketValueNative == nil || item.CostAmountNative == nil {
		return
	}
	floating := optionalDecimal(item.MarketValueNative).Sub(optionalDecimal(item.CostAmountNative))
	item.FloatingPNLNative = decimalPtr(floating, 4)
}

func fillMissingFloatingPNL(item *holding.Holding) {
	if item.FloatingPNL != nil {
		return
	}
	updateFloatingPNL(item)
}

func updateFloatingPNL(item *holding.Holding) {
	if item.MarketValueNative != nil && item.CostAmountNative != nil {
		rate := mustDecimal(defaultString(item.ExchangeRate, "1"))
		floating := optionalDecimal(item.MarketValueNative).Sub(optionalDecimal(item.CostAmountNative)).Mul(rate)
		item.FloatingPNL = decimalPtr(floating, 4)
		return
	}
	if item.CostAmount == nil {
		item.FloatingPNL = nil
		item.ReturnRate = nil
		return
	}
	floating := mustDecimal(item.MarketValue).Sub(optionalDecimal(item.CostAmount))
	item.FloatingPNL = decimalPtr(floating, 4)
}

func fillMissingLatestPrice(item *holding.Holding) {
	if item.LatestPrice != nil || item.Quantity == nil {
		return
	}
	quantity := optionalDecimal(item.Quantity)
	if !quantity.IsPositive() {
		return
	}
	value := decimal.Zero
	if item.MarketValueNative != nil {
		value = optionalDecimal(item.MarketValueNative)
	} else {
		value = mustDecimal(item.MarketValue)
	}
	item.LatestPrice = decimalPtr(value.Div(quantity), 8)
}
