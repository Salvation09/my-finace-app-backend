package application

import (
	"fmt"
	"strings"

	apierrors "my-finace-app-backend/internal/pkg/errors"
)

func ensureNotSystemCashAsset(market string, code *string, operation string) error {
	if !isSystemCashAsset(market, code) {
		return nil
	}
	message := "系统现金标的只能由建账、交易、资金流水和校正模块维护"
	if strings.TrimSpace(operation) != "" {
		message = fmt.Sprintf("%s：%s", message, operation)
	}
	return apierrors.New("SYSTEM_CASH_ASSET_RESERVED", message)
}
