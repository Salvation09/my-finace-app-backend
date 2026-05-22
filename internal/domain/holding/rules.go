package holding

import "github.com/shopspring/decimal"

func CalculateReturnRate(costAmount *string, floatingPNL *string) *string {
	if costAmount == nil || floatingPNL == nil {
		return nil
	}
	cost, err := decimal.NewFromString(*costAmount)
	if err != nil || cost.IsZero() || cost.IsNegative() {
		return nil
	}
	pnl, err := decimal.NewFromString(*floatingPNL)
	if err != nil {
		return nil
	}
	result := pnl.Div(cost).StringFixed(8)
	return &result
}
