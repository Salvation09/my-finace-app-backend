package handler

import (
	"net/http"
	"strconv"

	"my-finace-app-backend/internal/application"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type SettlementHandler struct {
	service application.SettlementService
}

func NewSettlementHandler(service application.SettlementService) SettlementHandler {
	return SettlementHandler{service: service}
}

func (h SettlementHandler) ListEquityLedger(c *gin.Context) {
	result, err := h.service.ListEquityLedger(c.Request.Context(), repository.EquityLedgerFilters{
		Year: c.Query("year"), EntryType: c.Query("entry_type"), DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) EquityBalance(c *gin.Context) {
	result, err := h.service.EquityBalance(c.Request.Context(), c.Query("date"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) ListRules(c *gin.Context) {
	result, err := h.service.ListRules(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) UpsertRule(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	var input application.SettlementRuleInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.UpsertRule(c.Request.Context(), year, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) Trial(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	result, err := h.service.Trial(c.Request.Context(), year)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) RecalculateTrial(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	result, err := h.service.RecalculateTrial(c.Request.Context(), year)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) Detail(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	result, err := h.service.Detail(c.Request.Context(), year)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) Confirm(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	var input application.SettlementConfirmInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Confirm(c.Request.Context(), year, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) Adjust(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	var input application.SettlementAdjustInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Adjust(c.Request.Context(), year, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SettlementHandler) Void(c *gin.Context) {
	year, ok := parseYear(c)
	if !ok {
		return
	}
	var input application.VoidInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Void(c.Request.Context(), year, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func parseYear(c *gin.Context) (int, bool) {
	value, err := strconv.Atoi(c.Param("year"))
	if err != nil || value <= 0 {
		response.Error(c, http.StatusBadRequest, apierrors.New("YEAR_INVALID", "年份参数错误"))
		return 0, false
	}
	return value, true
}
