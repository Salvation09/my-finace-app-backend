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

type SnapshotHandler struct {
	service application.SnapshotService
}

func NewSnapshotHandler(service application.SnapshotService) SnapshotHandler {
	return SnapshotHandler{service: service}
}

func (h SnapshotHandler) Generate(c *gin.Context) {
	var input application.SnapshotInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Generate(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), snapshotFilters(c))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) Get(c *gin.Context) {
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

func (h SnapshotHandler) Confirm(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.SnapshotConfirmInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Confirm(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) Rebuild(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.SnapshotRebuildInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Rebuild(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) Invalidate(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.SnapshotRebuildInput
	if !bindJSON(c, &input) {
		return
	}
	result, err := h.service.Invalidate(c.Request.Context(), id, input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) AssetSeries(c *gin.Context) {
	result, err := h.service.AssetSeries(c.Request.Context(), snapshotFilters(c))
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) AssetAllocation(c *gin.Context) {
	id, ok := parseSnapshotQueryID(c)
	if !ok {
		return
	}
	result, err := h.service.AssetAllocation(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) AccountAllocation(c *gin.Context) {
	id, ok := parseSnapshotQueryID(c)
	if !ok {
		return
	}
	result, err := h.service.AccountAllocation(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h SnapshotHandler) TopHoldings(c *gin.Context) {
	limit := 10
	if c.Query("limit") != "" {
		parsed, err := strconv.Atoi(c.Query("limit"))
		if err == nil {
			limit = parsed
		}
	}
	var snapshotID uint64
	if c.Query("snapshot_id") != "" {
		parsed, err := strconv.ParseUint(c.Query("snapshot_id"), 10, 64)
		if err != nil || parsed == 0 {
			response.Error(c, http.StatusBadRequest, apierrors.New("ID_INVALID", "snapshot_id 参数错误"))
			return
		}
		snapshotID = parsed
	}
	result, err := h.service.TopHoldingsWithQuery(c.Request.Context(), application.TopHoldingsQuery{
		Limit:         limit,
		SnapshotID:    snapshotID,
		OnlyConfirmed: c.Query("only_confirmed") == "true",
		DateFrom:      c.Query("date_from"),
		DateTo:        c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func snapshotFilters(c *gin.Context) repository.SnapshotFilters {
	return repository.SnapshotFilters{
		SnapshotType:  c.Query("snapshot_type"),
		Status:        c.Query("status"),
		DateFrom:      c.Query("date_from"),
		DateTo:        c.Query("date_to"),
		OnlyConfirmed: c.Query("only_confirmed") == "true",
	}
}

func parseSnapshotQueryID(c *gin.Context) (uint64, bool) {
	value := c.Query("snapshot_id")
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil || id == 0 {
		response.Error(c, http.StatusBadRequest, apierrors.New("ID_INVALID", "snapshot_id 参数错误"))
		return 0, false
	}
	return id, true
}
