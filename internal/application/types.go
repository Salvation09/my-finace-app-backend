package application

import (
	"strings"

	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/repository"

	"github.com/shopspring/decimal"
)

type ListResult[T any] struct {
	Items    []T      `json:"items"`
	Total    int64    `json:"total"`
	Warnings []string `json:"warnings,omitempty"`
}

func listResult[T any](items []T) ListResult[T] {
	return ListResult[T]{Items: items, Total: int64(len(items))}
}

func defaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func validDecimal(value string) bool {
	_, err := decimal.NewFromString(strings.TrimSpace(value))
	return err == nil
}

type optionalDecimalRule struct {
	Places        int32
	AllowNegative bool
	Code          string
	Message       string
}

func normalizeOptionalDecimalPtr(value *string, rule optionalDecimalRule) (*string, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := decimal.NewFromString(strings.TrimSpace(*value))
	if err != nil || (!rule.AllowNegative && parsed.IsNegative()) {
		return nil, apierrors.New(rule.Code, rule.Message)
	}
	result := parsed.StringFixed(rule.Places)
	return &result, nil
}

func normalizeRequiredDecimal(value string, rule optionalDecimalRule) (string, error) {
	normalized, err := normalizeOptionalDecimalPtr(&value, rule)
	if err != nil {
		return "", err
	}
	if normalized == nil {
		return "", apierrors.New(rule.Code, rule.Message)
	}
	return *normalized, nil
}

func normalizePositiveRequiredDecimal(value string, places int32, code string, message string) (string, error) {
	parsed, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || !parsed.IsPositive() {
		return "", apierrors.New(code, message)
	}
	return parsed.StringFixed(places), nil
}

func normalizePositiveOptionalDecimalPtr(value *string, places int32, code string, message string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := decimal.NewFromString(strings.TrimSpace(*value))
	if err != nil || !parsed.IsPositive() {
		return nil, apierrors.New(code, message)
	}
	result := parsed.StringFixed(places)
	return &result, nil
}

func requirePositiveDecimalPtr(value *string, places int32, code string, message string) (*string, decimal.Decimal, error) {
	if value == nil {
		return nil, decimal.Zero, apierrors.New(code, message)
	}
	parsed, err := decimal.NewFromString(strings.TrimSpace(*value))
	if err != nil || !parsed.IsPositive() {
		return nil, decimal.Zero, apierrors.New(code, message)
	}
	normalized := parsed.StringFixed(places)
	return &normalized, parsed, nil
}

func mapRepositoryError(err error, notFoundCode string, notFoundMessage string) error {
	if err == nil {
		return nil
	}
	if repository.IsNotFound(err) {
		return apierrors.New(notFoundCode, notFoundMessage)
	}
	if repository.IsDuplicated(err) {
		return apierrors.New("DUPLICATED", "数据已存在")
	}
	return err
}
