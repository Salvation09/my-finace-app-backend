package application

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
	"my-finace-app-backend/internal/domain/equity"
)

func writeEquityLedgerAudit(ctx context.Context, writer auditLogWriter, entry equity.LedgerEntry, action string, before any, remark string) error {
	return writer.CreateAuditLog(ctx, &audit.Log{
		EntityType: "equity_ledger",
		EntityID:   entry.ID,
		Action:     action,
		BeforeJSON: marshalAuditJSON(before),
		AfterJSON:  marshalAuditJSON(entry),
		Remark:     remark,
	})
}

func equityLedgerAuditAction(entryType string, created bool) string {
	suffix := "created"
	if !created {
		suffix = "updated"
	}
	switch entryType {
	case "initial":
		return "equity_initial_" + suffix
	case "contribution":
		return "equity_contribution_" + suffix
	case "withdrawal":
		return "equity_withdrawal_" + suffix
	case "investment_profit":
		return "equity_investment_profit_" + suffix
	case "management_share":
		return "equity_management_share_" + suffix
	case "adjustment":
		return "equity_adjustment_" + suffix
	case "reversal":
		return "equity_reversal_" + suffix
	default:
		return "equity_ledger_" + suffix
	}
}
