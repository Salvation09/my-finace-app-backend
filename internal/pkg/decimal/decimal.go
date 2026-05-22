package decimal

import "github.com/shopspring/decimal"

type Decimal = decimal.Decimal

func NewFromString(value string) (Decimal, error) {
	return decimal.NewFromString(value)
}

func Zero() Decimal {
	return decimal.Zero
}
