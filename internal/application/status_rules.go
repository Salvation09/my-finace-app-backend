package application

import apierrors "my-finace-app-backend/internal/pkg/errors"

func validateAccountStatus(status string) error {
	switch status {
	case "normal", "disabled":
		return nil
	default:
		return apierrors.New("STATUS_INVALID", "账户状态不支持")
	}
}

func validateAssetStatus(status string) error {
	switch status {
	case "normal", "disabled":
		return nil
	default:
		return apierrors.New("STATUS_INVALID", "标的状态不支持")
	}
}

func validateHoldingStatus(status string) error {
	switch status {
	case "holding", "cleared", "archived":
		return nil
	default:
		return apierrors.New("STATUS_INVALID", "持仓状态不支持")
	}
}
