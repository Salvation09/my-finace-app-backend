package application

import (
	"context"

	"my-finace-app-backend/internal/domain/audit"
)

type auditLogWriter interface {
	CreateAuditLog(ctx context.Context, item *audit.Log) error
}

func writeMasterDataAudit(ctx context.Context, writer auditLogWriter, entityType string, entityID uint64, action string, before any, after any, remark string) error {
	return writer.CreateAuditLog(ctx, &audit.Log{
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		BeforeJSON: marshalAuditJSON(before),
		AfterJSON:  marshalAuditJSON(after),
		Remark:     remark,
	})
}
