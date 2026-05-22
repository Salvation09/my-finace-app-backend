package shared

import (
	"strings"
	"time"
)

func NormalizeDateString(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= len("2006-01-02") && value[4] == '-' && value[7] == '-' {
		return value[:len("2006-01-02")]
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Format("2006-01-02")
	}
	return value
}
