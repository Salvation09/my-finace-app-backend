package application

import (
	"context"
	"testing"
	"time"

	dashboarddomain "my-finace-app-backend/internal/domain/dashboard"
	settlementdomain "my-finace-app-backend/internal/domain/settlement"
	"my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/repository"
)

func TestCalculatePeriodProfitExcludesExternalFlows(t *testing.T) {
	got := calculatePeriodProfit("1100000.0000", "1000000.0000", "80000.0000", "30000.0000")

	if got != "50000.0000" {
		t.Fatalf("period profit = %s, want 50000.0000", got)
	}
}

func TestCalculateReturnRateReturnsNilWhenPrincipalInvalid(t *testing.T) {
	if got := calculateReturnRate("50000.0000", "0.0000"); got != nil {
		t.Fatalf("return rate = %v, want nil", *got)
	}
}

func TestCalculateYTDPerformanceRequiresBeginningAssets(t *testing.T) {
	profit, rate, complete := calculateYTDPerformance("1100000.0000", "0.0000", "80000.0000", "30000.0000", "1000000.0000")

	if complete {
		t.Fatalf("complete = true, want false")
	}
	if profit != "0.0000" {
		t.Fatalf("profit = %s, want 0.0000", profit)
	}
	if rate != nil {
		t.Fatalf("rate = %v, want nil", *rate)
	}
}

func TestCalculateYTDPerformanceWhenBeginningAssetsPresent(t *testing.T) {
	profit, rate, complete := calculateYTDPerformance("1100000.0000", "1000000.0000", "80000.0000", "30000.0000", "1000000.0000")

	if !complete {
		t.Fatalf("complete = false, want true")
	}
	if profit != "50000.0000" {
		t.Fatalf("profit = %s, want 50000.0000", profit)
	}
	if rate == nil || *rate != "0.05000000" {
		t.Fatalf("rate = %v, want 0.05000000", rate)
	}
}

func TestCalculateYTDPerformanceUsesWeightedPrincipalForReturnRate(t *testing.T) {
	profit, rate, complete := calculateYTDPerformance("1100000.0000", "1000000.0000", "80000.0000", "30000.0000", "800000.0000")

	if !complete {
		t.Fatalf("complete = false, want true")
	}
	if profit != "50000.0000" {
		t.Fatalf("profit = %s, want 50000.0000", profit)
	}
	if rate == nil || *rate != "0.06250000" {
		t.Fatalf("rate = %v, want 0.06250000 from weighted principal", rate)
	}
}

func TestCalculateYTDPerformanceLeavesRateEmptyWhenWeightedPrincipalInvalid(t *testing.T) {
	profit, rate, complete := calculateYTDPerformance("1100000.0000", "1000000.0000", "80000.0000", "30000.0000", "0.0000")

	if !complete {
		t.Fatalf("complete = false, want true when beginning assets support profit calculation")
	}
	if profit != "50000.0000" {
		t.Fatalf("profit = %s, want 50000.0000", profit)
	}
	if rate != nil {
		t.Fatalf("rate = %v, want nil when weighted principal is invalid", *rate)
	}
}

func TestCalculateWeightedPrincipalToDateUsesElapsedDays(t *testing.T) {
	got, err := calculateWeightedPrincipalToDate(2026, "2026-06-30", "1000.0000", []settlementFlow{
		{FlowType: "external_in", FlowDate: "2026-06-30", Amount: "181.0000"},
	})

	if err != nil {
		t.Fatalf("calculate weighted principal: %v", err)
	}
	if got != "1001.0000" {
		t.Fatalf("weighted principal to date = %s, want 1001.0000", got)
	}
}

func TestEstimateDashboardEquityDoesNotDoubleCountFinalSettlement(t *testing.T) {
	settlement := settlementdomain.AnnualSettlement{
		Status:              "confirmed",
		MyInvestmentProfit:  "8000.0000",
		MyManagementShare:   "21600.0000",
		DistanceToThreshold: "0.0000",
	}

	got := estimateDashboardEquity("100000.0000", &settlement)

	if got.BookAmount != "100000.0000" {
		t.Fatalf("book amount = %s, want 100000.0000", got.BookAmount)
	}
	if got.EstimatedAmount != "100000.0000" {
		t.Fatalf("estimated amount = %s, want no extra trial profit after final settlement", got.EstimatedAmount)
	}
	if got.EstimatedManagementShare != "21600.0000" {
		t.Fatalf("management share = %s, want 21600.0000", got.EstimatedManagementShare)
	}
}

func TestEstimateDashboardEquityIncludesTrialSettlement(t *testing.T) {
	settlement := settlementdomain.AnnualSettlement{
		Status:              "trial",
		MyInvestmentProfit:  "8000.0000",
		MyManagementShare:   "21600.0000",
		DistanceToThreshold: "0.0000",
	}

	got := estimateDashboardEquity("100000.0000", &settlement)

	if got.EstimatedAmount != "129600.0000" {
		t.Fatalf("estimated amount = %s, want 129600.0000", got.EstimatedAmount)
	}
}

func TestDashboardSettlementCandidateUsesComputedTrialWhenNoStoredTrial(t *testing.T) {
	rate := "0.10000000"
	trial := SettlementTrialView{
		Status:                  "trial",
		AnnualReturnRate:        &rate,
		MyInvestmentProfit:      "8000.0000",
		MyManagementShare:       "21600.0000",
		DistanceToThreshold:     "0.0000",
		FamilyWeightedPrincipal: "900000.0000",
	}

	got := dashboardSettlementCandidate(nil, &trial)

	if got == nil || got.Status != "trial" || got.MyManagementShare != "21600.0000" {
		t.Fatalf("candidate = %+v, want computed trial", got)
	}
}

func TestDashboardSettlementCandidateDropsStaleStoredTrialWhenComputationUnavailable(t *testing.T) {
	stored := settlementdomain.AnnualSettlement{
		Year: 2026, Status: "trial", MyInvestmentProfit: "8000.0000", MyManagementShare: "21600.0000",
	}

	got := dashboardSettlementCandidate(&stored, nil)

	if got != nil {
		t.Fatalf("candidate = %+v, want nil when current trial computation is unavailable", got)
	}
}

func TestPickLatestDataSignalPrioritizesConfirmedSnapshot(t *testing.T) {
	got := pickLatestDataSignal(dashboardDataSignals{
		ConfirmedSnapshotDate: "2026-04-30",
		EstimatedSnapshotDate: "2026-05-18",
		CorrectionDate:        "2026-05-19",
		TransactionDate:       "2026-05-19",
	})

	if got.Date != "2026-04-30" || got.Status != "confirmed" {
		t.Fatalf("latest data signal = %+v, want confirmed snapshot first", got)
	}
}

func TestPickLatestDataSignalFallsBackToCorrectionThenTransaction(t *testing.T) {
	got := pickLatestDataSignal(dashboardDataSignals{CorrectionDate: "2026-05-18", TransactionDate: "2026-05-19"})

	if got.Date != "2026-05-18" || got.Status != "correction" {
		t.Fatalf("latest data signal = %+v, want correction fallback before transaction", got)
	}
}

func TestCalculateMonthlyProfitRequiresCompleteSnapshots(t *testing.T) {
	profit := calculateMonthlyProfit("1000000.0000", "1100000.0000", "80000.0000", "30000.0000", false)

	if profit != "0.0000" {
		t.Fatalf("monthly profit = %s, want 0.0000 for incomplete snapshots", profit)
	}
}

func TestValidateDashboardPeriod(t *testing.T) {
	for _, period := range []string{"", "week", "month", "quarter", "year", "ytd", "1y", "all"} {
		if _, err := validateDashboardPeriod(period); err != nil {
			t.Fatalf("period %q should be valid: %v", period, err)
		}
	}

	if _, err := validateDashboardPeriod("bad"); err == nil {
		t.Fatalf("invalid period should fail")
	}
}

func TestDashboardPeriodStartDate(t *testing.T) {
	today := time.Date(2026, 5, 18, 12, 0, 0, 0, time.Local)

	week, ok := dashboardPeriodStartDate("week", today)
	if !ok || week != "2026-05-18" {
		t.Fatalf("week start = %s/%v, want 2026-05-18/true", week, ok)
	}

	month, ok := dashboardPeriodStartDate("month", today)
	if !ok || month != "2026-05-01" {
		t.Fatalf("month start = %s/%v, want 2026-05-01/true", month, ok)
	}

	quarter, ok := dashboardPeriodStartDate("quarter", today)
	if !ok || quarter != "2026-04-01" {
		t.Fatalf("quarter start = %s/%v, want 2026-04-01/true", quarter, ok)
	}

	year, ok := dashboardPeriodStartDate("year", today)
	if !ok || year != "2026-01-01" {
		t.Fatalf("year start = %s/%v, want 2026-01-01/true", year, ok)
	}

	ytd, ok := dashboardPeriodStartDate("ytd", today)
	if !ok || ytd != "2026-01-01" {
		t.Fatalf("ytd start = %s/%v, want 2026-01-01/true", ytd, ok)
	}

	oneYear, ok := dashboardPeriodStartDate("1y", today)
	if !ok || oneYear != "2025-05-18" {
		t.Fatalf("1y start = %s/%v, want 2025-05-18/true", oneYear, ok)
	}

	_, ok = dashboardPeriodStartDate("all", today)
	if ok {
		t.Fatalf("all should not have a start date")
	}
}

func TestCalculateInvestmentProfitAtSnapshotRequiresBeginningAssets(t *testing.T) {
	value, complete := calculateInvestmentProfitAtSnapshot("1100000.0000", "0.0000", "80000.0000", "30000.0000")

	if complete {
		t.Fatalf("complete = true, want false")
	}
	if value != "0.0000" {
		t.Fatalf("investment profit = %s, want 0.0000", value)
	}
}

func TestCalculateInvestmentProfitAtSnapshot(t *testing.T) {
	value, complete := calculateInvestmentProfitAtSnapshot("1100000.0000", "1000000.0000", "80000.0000", "30000.0000")

	if !complete {
		t.Fatalf("complete = false, want true")
	}
	if value != "50000.0000" {
		t.Fatalf("investment profit = %s, want 50000.0000", value)
	}
}

func TestDashboardTimeseriesDedupesSameDateSnapshotsByBusinessPriority(t *testing.T) {
	db := newCrossModuleTestDB(t)
	ctx := context.Background()
	weeklyKey := "2026-03-31:weekly"
	monthEndKey := "2026-03-31:month_end"
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "weekly", Status: "estimated", ActiveKey: &weeklyKey,
		TotalAssets: "900.0000",
	}).Error; err != nil {
		t.Fatalf("seed weekly snapshot: %v", err)
	}
	if err := db.Create(&snapshot.Snapshot{
		SnapshotDate: "2026-03-31", SnapshotType: "month_end", Status: "confirmed", ActiveKey: &monthEndKey,
		TotalAssets: "1000.0000",
	}).Error; err != nil {
		t.Fatalf("seed month-end snapshot: %v", err)
	}

	result, err := NewDashboardService(repository.NewDashboardRepository(db)).
		Timeseries(ctx, "total_assets", "all", false)

	if err != nil {
		t.Fatalf("dashboard timeseries: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("series count = %d, want one point for the business date", len(result.Items))
	}
	if result.Items[0].Status != "confirmed" || result.Items[0].Value != "1000.0000" {
		t.Fatalf("series item = %+v, want confirmed month-end snapshot", result.Items[0])
	}
}

func TestCalculateTargetDeviation(t *testing.T) {
	current, deviation := calculateTargetDeviation("250000.0000", "1000000.0000", "0.200000")

	if current != "0.250000" {
		t.Fatalf("current weight = %s, want 0.250000", current)
	}
	if deviation != "0.050000" {
		t.Fatalf("deviation = %s, want 0.050000", deviation)
	}
}

func TestCalculateTenYearDoubleGoal(t *testing.T) {
	goal := calculateTenYearDoubleGoal("1000000.0000", "1250000.0000", "50000.0000")

	assertDashboardField(t, "target_assets", goal.TargetAssets, "2000000.0000")
	assertDashboardField(t, "actual_progress", goal.ActualProgress, "0.625000")
	assertDashboardField(t, "investment_progress", goal.InvestmentProgress, "0.525000")
	if goal.TargetAnnualReturn != "0.07177346" {
		t.Fatalf("target annual return = %s, want 0.07177346", goal.TargetAnnualReturn)
	}
}

func TestValidateDashboardView(t *testing.T) {
	if view, err := validateDashboardView(""); err != nil || view != "family" {
		t.Fatalf("empty view = %s, %v; want family", view, err)
	}
	if _, err := validateDashboardView("other"); err == nil {
		t.Fatalf("invalid view should fail")
	}
}

func TestBuildDashboardPreferencesDefaultsToFamily(t *testing.T) {
	preferences := buildDashboardPreferences("")

	if preferences.View != "family" {
		t.Fatalf("view = %s, want family", preferences.View)
	}
}

func TestValidateReviewPeriod(t *testing.T) {
	if err := validateReviewPeriod("2026-05"); err != nil {
		t.Fatalf("valid period failed: %v", err)
	}
	if err := validateReviewPeriod("2026-5"); err == nil {
		t.Fatalf("invalid period should fail")
	}
}

func TestValidateTargetInputRequiresMatchingIdentifier(t *testing.T) {
	assetClassInput := TargetInput{TargetType: "asset_class", AssetClass: "fund", TargetWeight: "0.500000"}
	if _, err := validateTargetInput(assetClassInput); err != nil {
		t.Fatalf("asset class target should be valid: %v", err)
	}

	if _, err := validateTargetInput(TargetInput{TargetType: "asset_class", TargetWeight: "0.500000"}); err == nil {
		t.Fatalf("asset class target without asset_class should fail")
	}

	assetID := uint64(1)
	assetInput := TargetInput{TargetType: "asset", AssetID: &assetID, TargetWeight: "0.100000"}
	if _, err := validateTargetInput(assetInput); err != nil {
		t.Fatalf("asset target should be valid: %v", err)
	}
}

func TestValidateTargetInputRejectsWeightOutOfRange(t *testing.T) {
	_, err := validateTargetInput(TargetInput{TargetType: "asset_class", AssetClass: "fund", TargetWeight: "1.200000"})

	if err == nil {
		t.Fatalf("target weight greater than 1 should fail")
	}
}

func TestBuildTargetWarningsWhenEnabledWeightsDoNotEqualOne(t *testing.T) {
	items := []TargetView{
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.500000"}},
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.300000"}},
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: false, TargetWeight: "0.200000"}},
	}

	warnings := buildTargetWarnings(items)

	if len(warnings) != 1 {
		t.Fatalf("warnings length = %d, want 1", len(warnings))
	}
}

func TestBuildTargetWarningsWhenEnabledWeightsEqualOne(t *testing.T) {
	items := []TargetView{
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.600000"}},
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.400000"}},
	}

	warnings := buildTargetWarnings(items)

	if len(warnings) != 0 {
		t.Fatalf("warnings length = %d, want 0", len(warnings))
	}
}

func TestBuildTargetWarningsIgnoresAssetTargetsForClassTotal(t *testing.T) {
	assetID := uint64(1)
	items := []TargetView{
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.600000"}},
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset_class", Enabled: true, TargetWeight: "0.400000"}},
		{TargetAllocation: dashboarddomain.TargetAllocation{TargetType: "asset", AssetID: &assetID, Enabled: true, TargetWeight: "0.100000"}},
	}

	warnings := buildTargetWarnings(items)

	if len(warnings) != 0 {
		t.Fatalf("warnings length = %d, want 0 because asset targets do not count toward asset-class total", len(warnings))
	}
}

func TestNormalizeReviewTransactionsKeepsDateOnly(t *testing.T) {
	items := normalizeReviewTransactions([]dashboarddomain.ReviewTransaction{{TxDate: "2026-05-16T00:00:00+08:00"}})

	if items[0].TxDate != "2026-05-16" {
		t.Fatalf("tx date = %s, want 2026-05-16", items[0].TxDate)
	}
}

func assertDashboardField(t *testing.T, name string, got string, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %s, want %s", name, got, want)
	}
}
