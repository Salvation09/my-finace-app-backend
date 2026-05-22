package application

import (
	"time"

	apierrors "my-finace-app-backend/internal/pkg/errors"

	"github.com/shopspring/decimal"
)

type settlementFlow struct {
	FlowType      string
	OwnershipType string
	FlowDate      string
	Amount        string
}

type settlementCalculationInput struct {
	Year                 int
	PeriodEnd            string
	BaseReturnRate       string
	ShareRatio           string
	BeginningTotalAssets string
	EndingTotalAssets    string
	MyBeginningEquity    string
	ExternalFlows        []settlementFlow
	EquityFlows          []settlementFlow
}

type settlementCalculationResult struct {
	Year                    int
	BaseReturnRate          string
	ShareRatio              string
	BeginningTotalAssets    string
	EndingTotalAssets       string
	ExternalInSum           string
	ExternalOutSum          string
	WeightedPrincipal       string
	AnnualProfit            string
	AnnualReturnRate        string
	MyWeightedPrincipal     string
	MyInvestmentProfit      string
	FamilyWeightedPrincipal string
	FamilyProfit            string
	FamilyBaseProfit        string
	ExcessProfit            string
	MyManagementShare       string
	DistanceToThreshold     string
}

func calculateSettlementTrial(input settlementCalculationInput) (settlementCalculationResult, error) {
	beginningTotal, err := decimal.NewFromString(input.BeginningTotalAssets)
	if err != nil {
		return settlementCalculationResult{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "年初资产格式错误")
	}
	endingTotal, err := decimal.NewFromString(input.EndingTotalAssets)
	if err != nil {
		return settlementCalculationResult{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "年末资产格式错误")
	}
	myBeginning, err := decimal.NewFromString(input.MyBeginningEquity)
	if err != nil {
		return settlementCalculationResult{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "我的年初权益格式错误")
	}
	baseReturnRate, err := decimal.NewFromString(input.BaseReturnRate)
	if err != nil {
		return settlementCalculationResult{}, apierrors.New("SETTLEMENT_RULE_INVALID", "基准收益率格式错误")
	}
	shareRatio, err := decimal.NewFromString(input.ShareRatio)
	if err != nil {
		return settlementCalculationResult{}, apierrors.New("SETTLEMENT_RULE_INVALID", "分账比例格式错误")
	}

	periodEnd, err := settlementPeriodEnd(input.Year, input.PeriodEnd)
	if err != nil {
		return settlementCalculationResult{}, err
	}
	daysInPeriod := decimal.NewFromInt(int64(daysBetweenInclusive(yearStartDate(input.Year), periodEnd)))
	externalInSum := decimal.Zero
	externalOutSum := decimal.Zero
	weightedPrincipal := beginningTotal
	myWeightedPrincipal := myBeginning

	for _, flow := range input.ExternalFlows {
		amount, err := decimal.NewFromString(flow.Amount)
		if err != nil {
			return settlementCalculationResult{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "资金流水金额格式错误")
		}
		weight, err := flowPeriodWeight(input.Year, flow.FlowDate, periodEnd, daysInPeriod)
		if err != nil {
			return settlementCalculationResult{}, err
		}
		weightedAmount := amount.Mul(weight)
		switch flow.FlowType {
		case "external_in":
			externalInSum = externalInSum.Add(amount)
			weightedPrincipal = weightedPrincipal.Add(weightedAmount)
			if flow.OwnershipType == "my_equity" {
				myWeightedPrincipal = myWeightedPrincipal.Add(weightedAmount)
			}
		case "external_out":
			externalOutSum = externalOutSum.Add(amount)
			weightedPrincipal = weightedPrincipal.Sub(weightedAmount)
			if flow.OwnershipType == "my_equity" {
				myWeightedPrincipal = myWeightedPrincipal.Sub(weightedAmount)
			}
		}
	}

	for _, flow := range input.EquityFlows {
		amount, err := decimal.NewFromString(flow.Amount)
		if err != nil {
			return settlementCalculationResult{}, apierrors.New("SETTLEMENT_AMOUNT_INVALID", "权益流水金额格式错误")
		}
		weight, err := flowPeriodWeight(input.Year, flow.FlowDate, periodEnd, daysInPeriod)
		if err != nil {
			return settlementCalculationResult{}, err
		}
		myWeightedPrincipal = myWeightedPrincipal.Add(amount.Mul(weight))
	}

	annualProfit := endingTotal.Sub(beginningTotal).Sub(externalInSum).Add(externalOutSum)
	annualReturnRate := decimal.Zero
	if weightedPrincipal.IsPositive() {
		annualReturnRate = annualProfit.Div(weightedPrincipal)
	}
	myInvestmentProfit := myWeightedPrincipal.Mul(annualReturnRate)
	familyWeightedPrincipal := weightedPrincipal.Sub(myWeightedPrincipal)
	familyProfit := familyWeightedPrincipal.Mul(annualReturnRate)
	familyBaseProfit := familyWeightedPrincipal.Mul(baseReturnRate)
	excessProfit := familyProfit.Sub(familyBaseProfit)
	if excessProfit.IsNegative() {
		excessProfit = decimal.Zero
	}
	myManagementShare := excessProfit.Mul(shareRatio)
	distance := familyBaseProfit.Sub(familyProfit)
	if distance.IsNegative() {
		distance = decimal.Zero
	}

	return settlementCalculationResult{
		Year: input.Year, BaseReturnRate: baseReturnRate.StringFixed(8), ShareRatio: shareRatio.StringFixed(8),
		BeginningTotalAssets: beginningTotal.StringFixed(4), EndingTotalAssets: endingTotal.StringFixed(4),
		ExternalInSum: externalInSum.StringFixed(4), ExternalOutSum: externalOutSum.StringFixed(4),
		WeightedPrincipal: weightedPrincipal.StringFixed(4), AnnualProfit: annualProfit.StringFixed(4),
		AnnualReturnRate: annualReturnRate.StringFixed(8), MyWeightedPrincipal: myWeightedPrincipal.StringFixed(4),
		MyInvestmentProfit: myInvestmentProfit.StringFixed(4), FamilyWeightedPrincipal: familyWeightedPrincipal.StringFixed(4),
		FamilyProfit: familyProfit.StringFixed(4), FamilyBaseProfit: familyBaseProfit.StringFixed(4),
		ExcessProfit: excessProfit.StringFixed(4), MyManagementShare: myManagementShare.StringFixed(4),
		DistanceToThreshold: distance.StringFixed(4),
	}, nil
}

func flowYearWeight(year int, date string, daysInYear decimal.Decimal) (decimal.Decimal, error) {
	yearEnd := yearEndDate(year)
	return flowPeriodWeight(year, date, yearEnd, daysInYear)
}

func flowPeriodWeight(year int, date string, periodEnd time.Time, daysInPeriod decimal.Decimal) (decimal.Decimal, error) {
	flowDate, err := time.Parse("2006-01-02", date)
	if err != nil {
		return decimal.Zero, apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	if flowDate.Before(yearStartDate(year)) {
		flowDate = yearStartDate(year)
	}
	if flowDate.After(periodEnd) || !daysInPeriod.IsPositive() {
		return decimal.Zero, nil
	}
	return decimal.NewFromInt(int64(daysBetweenInclusive(flowDate, periodEnd))).Div(daysInPeriod), nil
}

func settlementPeriodEnd(year int, value string) (time.Time, error) {
	if value == "" {
		return yearEndDate(year), nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, apierrors.New("DATE_INVALID", "日期格式必须为 YYYY-MM-DD")
	}
	if parsed.Before(yearStartDate(year)) {
		return yearStartDate(year).AddDate(0, 0, -1), nil
	}
	if parsed.After(yearEndDate(year)) {
		return yearEndDate(year), nil
	}
	return parsed, nil
}

func yearStartDate(year int) time.Time {
	return time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
}

func yearEndDate(year int) time.Time {
	return time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
}

func daysBetweenInclusive(start time.Time, end time.Time) int {
	return int(end.Sub(start).Hours()/24) + 1
}

func daysInYear(year int) int {
	if year%400 == 0 || (year%4 == 0 && year%100 != 0) {
		return 366
	}
	return 365
}
