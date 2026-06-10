package application

import (
	"testing"

	"my-finace-app-backend/internal/domain/shared"
	txdomain "my-finace-app-backend/internal/domain/transaction"
)

func TestBuildAccountCurrentYearPNLUsesConfirmedCashAndRealizedItems(t *testing.T) {
	transactions := []txdomain.Transaction{
		{
			BaseModel: shared.BaseModel{ID: 1}, TxType: "sell", TxDate: "2026-02-01", Status: "normal",
			RealizedPNL: stringPtr("5000.0000"),
		},
		{
			BaseModel: shared.BaseModel{ID: 2}, TxType: "dividend", DividendType: "cash", TxDate: "2026-03-01", Status: "normal",
			Amount: "300.0000", Fee: "2.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 3}, TxType: "interest", TxDate: "2026-04-01", Status: "normal",
			Amount: "200.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 4}, TxType: "fee", TxDate: "2026-05-01", Status: "normal",
			Amount: "50.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 5}, TxType: "dividend", DividendType: "share_increase", TxDate: "2026-06-01", Status: "normal",
			Amount: "600.0000",
		},
		{
			BaseModel: shared.BaseModel{ID: 6}, TxType: "sell", TxDate: "2026-07-01", Status: "voided",
			RealizedPNL: stringPtr("999.0000"),
		},
		{
			BaseModel: shared.BaseModel{ID: 7}, TxType: "dividend", DividendType: "cash", TxDate: "2025-12-31", Status: "normal",
			Amount: "1000.0000",
		},
	}

	pnl := buildAccountCurrentYearPNL(transactions, 2026)

	if pnl.StringFixed(4) != "5448.0000" {
		t.Fatalf("account current year pnl = %s, want 5448.0000", pnl.StringFixed(4))
	}
}
