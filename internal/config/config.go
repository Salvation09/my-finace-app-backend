package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	App       AppConfig
	HTTP      HTTPConfig
	Database  DatabaseConfig
	QuoteSync QuoteSyncConfig
}

type AppConfig struct {
	Env          string
	BaseCurrency string
}

type HTTPConfig struct {
	Host string
	Port string
}

func (c HTTPConfig) Addr() string {
	return fmt.Sprintf("%s:%s", c.Host, c.Port)
}

type DatabaseConfig struct {
	Driver string
	DSN    string
}

type QuoteSyncConfig struct {
	Enabled       bool
	ScheduleTimes []string
}

func Load() Config {
	return Config{
		App: AppConfig{
			Env:          getEnv("APP_ENV", "local"),
			BaseCurrency: getEnv("BASE_CURRENCY", "CNY"),
		},
		HTTP: HTTPConfig{
			Host: getEnv("HTTP_HOST", "127.0.0.1"),
			Port: getEnv("HTTP_PORT", "8080"),
		},
		Database: DatabaseConfig{
			Driver: getEnv("DB_DRIVER", "mysql"),
			DSN:    getEnv("DB_DSN", "myfinance:myfinance_dev@tcp(127.0.0.1:3306)/my_finance_app?charset=utf8mb4&parseTime=True&loc=Local"),
		},
		QuoteSync: QuoteSyncConfig{
			Enabled:       getEnvBool("QUOTE_SYNC_ENABLED", true),
			ScheduleTimes: getEnvList("QUOTE_SYNC_SCHEDULE_TIMES", []string{"08:00", "22:00"}),
		},
	}
}

func getEnv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes" || value == "on"
}

func getEnvList(key string, fallback []string) []string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item != "" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return fallback
	}
	return items
}
