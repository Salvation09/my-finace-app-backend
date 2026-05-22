package repository

import "testing"

func TestHoldingFiltersIncludeDocumentedFields(t *testing.T) {
	filters := HoldingFilters{
		OwnerID:      "1",
		ChannelID:    "2",
		AccountID:    "3",
		AssetClass:   "fund",
		TagID:        "4",
		StrategyType: "long_term",
		Status:       "holding",
	}

	if filters.OwnerID == "" || filters.ChannelID == "" || filters.AssetClass == "" || filters.TagID == "" || filters.StrategyType == "" {
		t.Fatalf("documented holding filters should be represented")
	}
}
