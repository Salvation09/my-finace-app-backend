package application

import (
	"testing"

	apierrors "my-finace-app-backend/internal/pkg/errors"
)

func TestNormalizeOptionalDecimalPtrRejectsInvalidValue(t *testing.T) {
	value := "not-a-number"

	got, err := normalizeOptionalDecimalPtr(&value, optionalDecimalRule{
		Places:        4,
		AllowNegative: false,
		Code:          "DECIMAL_INVALID",
		Message:       "金额格式错误",
	})

	if err == nil {
		t.Fatal("expected invalid decimal error")
	}
	if got != nil {
		t.Fatalf("got normalized value %v, want nil", got)
	}
	apiErr, ok := err.(apierrors.APIError)
	if !ok {
		t.Fatalf("err type = %T, want APIError", err)
	}
	if apiErr.Code != "DECIMAL_INVALID" {
		t.Fatalf("error code = %q, want DECIMAL_INVALID", apiErr.Code)
	}
}

func TestNormalizeOptionalDecimalPtrRejectsNegativeWhenNotAllowed(t *testing.T) {
	value := "-1"

	_, err := normalizeOptionalDecimalPtr(&value, optionalDecimalRule{
		Places:        4,
		AllowNegative: false,
		Code:          "DECIMAL_INVALID",
		Message:       "金额格式错误",
	})

	if err == nil {
		t.Fatal("expected negative decimal error")
	}
}

func TestNormalizeOptionalDecimalPtrFormatsScale(t *testing.T) {
	value := "1.2"

	got, err := normalizeOptionalDecimalPtr(&value, optionalDecimalRule{
		Places:        4,
		AllowNegative: false,
		Code:          "DECIMAL_INVALID",
		Message:       "金额格式错误",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || *got != "1.2000" {
		t.Fatalf("got %v, want 1.2000", got)
	}
}
