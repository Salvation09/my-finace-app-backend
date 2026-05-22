package repository

import (
	"context"
	"fmt"
	"sort"

	txdomain "my-finace-app-backend/internal/domain/transaction"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func sumSetupYTDCapitalFlows(ctx context.Context, db *gorm.DB, dateFrom string, dateTo string, flowType string) (string, error) {
	flows, err := listSetupYTDCapitalFlows(ctx, db, dateFrom, dateTo)
	if err != nil {
		return "", err
	}
	total := decimal.Zero
	for _, flow := range flows {
		if flow.FlowType != flowType {
			continue
		}
		amount, err := decimal.NewFromString(flow.Amount)
		if err != nil {
			return "", err
		}
		total = total.Add(amount)
	}
	return total.StringFixed(4), nil
}

func appendSetupYTDCapitalFlows(ctx context.Context, db *gorm.DB, flows []txdomain.CapitalFlow, dateFrom string, dateTo string) ([]txdomain.CapitalFlow, error) {
	setupFlows, err := listSetupYTDCapitalFlows(ctx, db, dateFrom, dateTo)
	if err != nil {
		return nil, err
	}
	flows = append(flows, setupFlows...)
	sortCapitalFlows(flows)
	return flows, nil
}

func listSetupYTDCapitalFlows(ctx context.Context, db *gorm.DB, dateFrom string, dateTo string) ([]txdomain.CapitalFlow, error) {
	var rows []struct {
		StartYear         int
		MyExternalIn      string
		FamilyExternalIn  string
		MyExternalOut     string
		FamilyExternalOut string
	}
	err := db.WithContext(ctx).Table("setup_account_items AS sai").
		Select(`sb.start_year,
			COALESCE(SUM(sai.my_ytd_external_in), 0) AS my_external_in,
			COALESCE(SUM(sai.ytd_external_in - sai.my_ytd_external_in), 0) AS family_external_in,
			COALESCE(SUM(sai.my_ytd_external_out + sai.my_consume_amount), 0) AS my_external_out,
			COALESCE(SUM(sai.effective_external_out - sai.my_ytd_external_out - sai.my_consume_amount), 0) AS family_external_out`).
		Joins("JOIN setup_batches sb ON sb.id = sai.setup_batch_id").
		Where("sb.status = ? AND sai.status = ? AND ? <= CONCAT(sb.start_year, '-01-01') AND sb.setup_date <= ?", "confirmed", "active", dateFrom, dateTo).
		Group("sb.id, sb.start_year, sb.setup_date").
		Order("sb.setup_date asc, sb.id asc").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	flows := make([]txdomain.CapitalFlow, 0, len(rows)*2)
	for _, row := range rows {
		flowDate := fmt.Sprintf("%04d-01-01", row.StartYear)
		var err error
		flows, err = appendSetupYTDFlow(flows, "external_in", "my_equity", row.MyExternalIn, flowDate, "建账期我的年内外部投入")
		if err != nil {
			return nil, err
		}
		flows, err = appendSetupYTDFlow(flows, "external_in", "family_trust", row.FamilyExternalIn, flowDate, "建账期家庭年内外部投入")
		if err != nil {
			return nil, err
		}
		flows, err = appendSetupYTDFlow(flows, "external_out", "my_equity", row.MyExternalOut, flowDate, "建账期我的年内外部取出及消费")
		if err != nil {
			return nil, err
		}
		flows, err = appendSetupYTDFlow(flows, "external_out", "family_trust", row.FamilyExternalOut, flowDate, "建账期家庭年内外部取出及消费")
		if err != nil {
			return nil, err
		}
	}
	return flows, nil
}

func appendSetupYTDFlow(flows []txdomain.CapitalFlow, flowType string, ownershipType string, amount string, flowDate string, remark string) ([]txdomain.CapitalFlow, error) {
	value, err := decimal.NewFromString(amount)
	if err != nil {
		return nil, err
	}
	if !value.IsPositive() {
		return flows, nil
	}
	return append(flows, txdomain.CapitalFlow{
		FlowType: flowType, OwnershipType: ownershipType, Amount: value.StringFixed(4), FlowDate: flowDate,
		ReasonType: "setup_ytd", Remark: remark, Status: "normal",
	}), nil
}

func sortCapitalFlows(flows []txdomain.CapitalFlow) {
	sort.SliceStable(flows, func(i int, j int) bool {
		if flows[i].FlowDate == flows[j].FlowDate {
			return flows[i].ID < flows[j].ID
		}
		return flows[i].FlowDate < flows[j].FlowDate
	})
}
