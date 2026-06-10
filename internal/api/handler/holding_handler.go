package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type HoldingHandler struct {
	service application.HoldingService
}

func NewHoldingHandler(service application.HoldingService) HoldingHandler {
	return HoldingHandler{service: service}
}

func (h HoldingHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), repository.HoldingFilters{
		OwnerID:      c.Query("owner_id"),
		ChannelID:    c.Query("channel_id"),
		AccountID:    c.Query("account_id"),
		AssetID:      c.Query("asset_id"),
		AssetClass:   c.Query("asset_class"),
		TagID:        c.Query("tag_id"),
		StrategyType: c.Query("strategy_type"),
		Status:       c.Query("status"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h HoldingHandler) Get(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h HoldingHandler) Performance(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.Performance(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h HoldingHandler) Create(c *gin.Context) {
	var input application.HoldingInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h HoldingHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.HoldingInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Update(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h HoldingHandler) SetStatus(c *gin.Context, status string) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.SetStatus(c.Request.Context(), id, status)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
