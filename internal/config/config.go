package config

import (
	"fmt"
	"os"
)

type Config struct {
	App      AppConfig
	HTTP     HTTPConfig
	Database DatabaseConfig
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
	}
}

func getEnv(key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
