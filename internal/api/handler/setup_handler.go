package handler

import (
	"strconv"

	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type SetupHandler struct {
	service application.SetupService
}

func NewSetupHandler(service application.SetupService) SetupHandler {
	return SetupHandler{service: service}
}

func (h SetupHandler) CurrentBatch(c *gin.Context) {
	year := 2026
	if value := c.Query("year"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err == nil && parsed > 0 {
			year = parsed
		}
	}
	result, err := h.service.CurrentBatch(c.Request.Context(), year)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) CreateAccountItem(c *gin.Context) {
	batchID, ok := parseParamID(c, "batchId")
	if !ok {
		return
	}
	var input application.SetupAccountInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.CreateAccountItem(c.Request.Context(), batchID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) UpdateAccountItem(c *gin.Context) {
	itemID, ok := parseParamID(c, "itemId")
	if !ok {
		return
	}
	var input application.SetupAccountInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.UpdateAccountItem(c.Request.Context(), itemID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) RemoveAccountItem(c *gin.Context) {
	itemID, ok := parseParamID(c, "itemId")
	if !ok {
		return
	}
	result, err := h.service.RemoveAccountItem(c.Request.Context(), itemID)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) CreateInitialHolding(c *gin.Context) {
	itemID, ok := parseParamID(c, "itemId")
	if !ok {
		return
	}
	var input application.SetupHoldingInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.CreateInitialHolding(c.Request.Context(), itemID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) UpdateInitialHolding(c *gin.Context) {
	holdingID, ok := parseParamID(c, "holdingId")
	if !ok {
		return
	}
	var input application.SetupHoldingInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.UpdateInitialHolding(c.Request.Context(), holdingID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) RemoveInitialHolding(c *gin.Context) {
	holdingID, ok := parseParamID(c, "holdingId")
	if !ok {
		return
	}
	result, err := h.service.RemoveInitialHolding(c.Request.Context(), holdingID)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) Report(c *gin.Context) {
	batchID, ok := parseParamID(c, "batchId")
	if !ok {
		return
	}
	result, err := h.service.Report(c.Request.Context(), batchID)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SetupHandler) Confirm(c *gin.Context) {
	batchID, ok := parseParamID(c, "batchId")
	if !ok {
		return
	}
	var input application.SetupConfirmInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Confirm(c.Request.Context(), batchID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
