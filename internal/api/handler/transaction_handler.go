package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type TransactionHandler struct {
	service application.TransactionService
}

func NewTransactionHandler(service application.TransactionService) TransactionHandler {
	return TransactionHandler{service: service}
}

func (h TransactionHandler) ListTransactions(c *gin.Context) {
	result, err := h.service.ListTransactions(c.Request.Context(), repository.TransactionFilters{
		AccountID: c.Query("account_id"), AssetID: c.Query("asset_id"), HoldingID: c.Query("holding_id"),
		TxType: c.Query("tx_type"), Status: c.Query("status"), ReviewStatus: c.Query("review_status"),
		DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) GetTransaction(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.GetTransaction(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) CreateTransaction(c *gin.Context) {
	var input application.TransactionInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.CreateTransaction(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) UpdateTransaction(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.TransactionUpdateInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.UpdateTransaction(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) VoidTransaction(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.VoidInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.VoidTransaction(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) ListCapitalFlows(c *gin.Context) {
	result, err := h.service.ListCapitalFlows(c.Request.Context(), repository.CapitalFlowFilters{
		FlowType: c.Query("flow_type"), OwnershipType: c.Query("ownership_type"),
		Status: c.Query("status"), DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) GetCapitalFlow(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.GetCapitalFlow(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) CreateCapitalFlow(c *gin.Context) {
	var input application.CapitalFlowInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.CreateCapitalFlow(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TransactionHandler) VoidCapitalFlow(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.VoidInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.VoidCapitalFlow(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
