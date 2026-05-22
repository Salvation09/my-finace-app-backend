package application

import (
	"testing"

	correctiondomain "my-finace-app-backend/internal/domain/correction"
	"my-finace-app-backend/internal/domain/holding"
)

func TestReplayPlanForVoidedCorrectionUsesVoidedCorrectionAnchorWhenRestoringBeforeState(t *testing.T) {
	anchorID := uint64(42)
	item := correctiondomain.Correction{
		CorrectionDate:      "2026-05-18",
		AnchorTransactionID: &anchorID,
	}

	dateFrom, afterTransactionID, includeDate := replayPlanFromVoidedCorrectionBeforeState(item)

	if dateFrom != "2026-05-18" {
		t.Fatalf("dateFrom = %q, want correction date", dateFrom)
	}
	if afterTransactionID == nil || *afterTransactionID != anchorID {
		t.Fatalf("afterTransactionID = %v, want %d", afterTransactionID, anchorID)
	}
	if includeDate {
		t.Fatal("includeDate = true, want false so same-day transactions before the correction anchor are not replayed")
	}
}

func TestMarkHoldingCorrectedMakesSnapshotUseManualConfirmedValuation(t *testing.T) {
	item := holding.Holding{Source: "transaction", MarketValue: "1000.0000"}

	markHoldingCorrected(&item, "manual")

	if item.Source != "correction_manual" {
		t.Fatalf("source = %s, want correction_manual", item.Source)
	}
	if got := valuationSource(item); got != "manual_confirmed" {
		t.Fatalf("valuation source = %s, want manual_confirmed", got)
	}
}

func TestConsumeAccountCorrectionRequiresExplicitOwnershipType(t *testing.T) {
	input := CorrectionInput{CorrectionType: "account", AdjustmentType: "consume"}

	_, err := correctionConsumeOwnership(input)

	if err == nil {
		t.Fatalf("consume correction without ownership type should fail")
	}
}

func TestValidateAccountCorrectionActionRequiresConsumeOwnershipForPreviewAndCreate(t *testing.T) {
	input := CorrectionInput{CorrectionType: "account", AdjustmentType: "consume"}

	err := validateAccountCorrectionAction(input)

	if err == nil {
		t.Fatalf("consume correction action without ownership type should fail before preview or create")
	}
}
