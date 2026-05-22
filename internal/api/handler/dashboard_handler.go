package handler

import (
	"strconv"

	"my-finace-app-backend/internal/application"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type DashboardHandler struct {
	service application.DashboardService
}

func NewDashboardHandler(service application.DashboardService) DashboardHandler {
	return DashboardHandler{service: service}
}

func (h DashboardHandler) Summary(c *gin.Context) {
	result, err := h.service.Summary(c.Request.Context(), c.Query("view"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) Timeseries(c *gin.Context) {
	result, err := h.service.Timeseries(c.Request.Context(), c.Query("metric"), c.Query("period"), c.Query("only_confirmed") == "true")
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) Allocation(c *gin.Context) {
	var snapshotID uint64
	if c.Query("snapshot_id") != "" {
		parsed, err := strconv.ParseUint(c.Query("snapshot_id"), 10, 64)
		if err != nil {
			writeError(c, apierrors.New("ID_INVALID", "snapshot_id 参数错误"))
			return
		}
		snapshotID = parsed
	}
	result, err := h.service.Allocation(c.Request.Context(), c.Query("dimension"), snapshotID)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) TopHoldings(c *gin.Context) {
	limit := 10
	if c.Query("limit") != "" {
		parsed, err := strconv.Atoi(c.Query("limit"))
		if err == nil {
			limit = parsed
		}
	}
	result, err := h.service.TopHoldings(c.Request.Context(), limit)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) ListTargets(c *gin.Context) {
	result, err := h.service.ListTargets(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) CreateTarget(c *gin.Context) {
	var input application.TargetInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.CreateTarget(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) UpdateTarget(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.TargetInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.UpdateTarget(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) SetTargetEnabled(c *gin.Context, enabled bool) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.SetTargetEnabled(c.Request.Context(), id, enabled)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) TenYearGoal(c *gin.Context) {
	result, err := h.service.TenYearGoal(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) MonthlyReview(c *gin.Context) {
	result, err := h.service.MonthlyReview(c.Request.Context(), c.Param("period"))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) SaveMonthlyReview(c *gin.Context) {
	var input application.MonthlyReviewInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.SaveMonthlyReview(c.Request.Context(), c.Param("period"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) ReviewTransaction(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.TransactionReviewInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.ReviewTransaction(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) Preferences(c *gin.Context) {
	result, err := h.service.Preferences(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DashboardHandler) SavePreferences(c *gin.Context) {
	var input application.DashboardPreferencesInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.SavePreferences(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
