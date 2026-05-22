package application

import (
	"testing"

	"my-finace-app-backend/internal/domain/holding"
	txdomain "my-finace-app-backend/internal/domain/transaction"
)

func TestApplyTransactionMetadataUpdateRequiresReasonForBuySell(t *testing.T) {
	item := txdomain.Transaction{TxType: "buy", Reason: "old reason"}

	_, err := applyTransactionMetadataUpdate(item, TransactionUpdateInput{Reason: ""})

	if err == nil {
		t.Fatalf("buy transaction update without reason should fail")
	}
}

func TestApplyTransactionMetadataUpdateAllowsReviewFields(t *testing.T) {
	item := txdomain.Transaction{TxType: "buy", Reason: "old reason", ReviewStatus: "pending"}

	updated, err := applyTransactionMetadataUpdate(item, TransactionUpdateInput{
		Reason:       "new reason",
		Expectation:  "wait patiently",
		RiskNote:     "position too large",
		Emotion:      "calm",
		ReviewStatus: "reviewed",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if updated.Reason != "new reason" || updated.Expectation != "wait patiently" || updated.ReviewStatus != "reviewed" {
		t.Fatalf("transaction metadata was not updated: %+v", updated)
	}
}

func TestValidateCapitalFlowOwnershipRejectsUnknownExternalOwnership(t *testing.T) {
	_, err := validateCapitalFlowOwnership("external_in", "other")

	if err == nil {
		t.Fatalf("unknown ownership type should fail")
	}
}

func TestValidateCapitalFlowOwnershipClearsInternalTransferOwnership(t *testing.T) {
	ownership, err := validateCapitalFlowOwnership("internal_transfer", "family_trust")

	if err != nil {
		t.Fatalf("internal transfer ownership should be ignored, not rejected: %v", err)
	}
	if ownership != "" {
		t.Fatalf("ownership = %q, want empty for internal transfer", ownership)
	}
}

func TestCapitalFlowVoidEntryUsesDocumentedReversalType(t *testing.T) {
	entryType, amount := capitalFlowReversalEntry("external_in", "100.0000")

	if entryType != "reversal" {
		t.Fatalf("entry type = %s, want reversal", entryType)
	}
	if amount != "-100.0000" {
		t.Fatalf("reversal amount = %s, want -100.0000", amount)
	}
}

func TestUpdateFloatingAndReturnDerivesLatestPriceWhenMissing(t *testing.T) {
	item := holding.Holding{
		MarketValue:       "1200.0000",
		MarketValueNative: stringPtr("1200.0000"),
		CostAmount:        stringPtr("1000.0000"),
		Quantity:          stringPtr("10.00000000"),
	}

	updateFloatingAndReturn(&item)

	if item.FloatingPNL == nil || *item.FloatingPNL != "200.0000" {
		t.Fatalf("floating pnl = %v, want 200.0000", item.FloatingPNL)
	}
	if item.ReturnRate == nil || *item.ReturnRate != "0.20000000" {
		t.Fatalf("return rate = %v, want 0.20000000", item.ReturnRate)
	}
	if item.LatestPrice == nil || *item.LatestPrice != "120.00000000" {
		t.Fatalf("latest price = %v, want 120.00000000", item.LatestPrice)
	}
}
