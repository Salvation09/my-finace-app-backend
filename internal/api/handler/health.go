package handler

import (
	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type HealthHandler struct {
	cfg config.Config
	db  *gorm.DB
}

func NewHealthHandler(cfg config.Config, db *gorm.DB) HealthHandler {
	return HealthHandler{cfg: cfg, db: db}
}

func (h HealthHandler) Check(c *gin.Context) {
	sqlDB, err := h.db.DB()
	if err != nil {
		response.Error(c, 500, err)
		return
	}

	if err := sqlDB.Ping(); err != nil {
		response.Error(c, 500, err)
		return
	}

	response.OK(c, gin.H{
		"status":        "ok",
		"env":           h.cfg.App.Env,
		"base_currency": h.cfg.App.BaseCurrency,
	})
}
