package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type CorrectionHandler struct {
	service application.CorrectionService
}

func NewCorrectionHandler(service application.CorrectionService) CorrectionHandler {
	return CorrectionHandler{service: service}
}

func (h CorrectionHandler) Preview(c *gin.Context) {
	var input application.CorrectionInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Preview(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h CorrectionHandler) Create(c *gin.Context) {
	var input application.CorrectionInput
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

func (h CorrectionHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), repository.CorrectionFilters{
		AccountID: c.Query("account_id"), HoldingID: c.Query("holding_id"), AssetID: c.Query("asset_id"),
		CorrectionType: c.Query("correction_type"), Status: c.Query("status"),
		DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h CorrectionHandler) Get(c *gin.Context) {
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

func (h CorrectionHandler) Void(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.VoidInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Void(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h CorrectionHandler) ListAuditLogs(c *gin.Context) {
	result, err := h.service.ListAuditLogs(c.Request.Context(), repository.AuditLogFilters{
		EntityType: c.Query("entity_type"), EntityID: c.Query("entity_id"), Action: c.Query("action"),
		DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h CorrectionHandler) GetAuditLog(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.GetAuditLog(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
