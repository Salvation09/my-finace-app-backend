package handler

import (
	"strconv"

	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type QuoteSyncHandler struct {
	service application.QuoteSyncService
}

func NewQuoteSyncHandler(service application.QuoteSyncService) QuoteSyncHandler {
	return QuoteSyncHandler{service: service}
}

func (h QuoteSyncHandler) Run(c *gin.Context) {
	input := application.QuoteSyncInput{Trigger: "manual"}
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if !bindJSON(c, &input) {
			return
		}
	}
	result, err := h.service.Run(c.Request.Context(), input)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h QuoteSyncHandler) ListRuns(c *gin.Context) {
	limit := 20
	if c.Query("limit") != "" {
		parsed, err := strconv.Atoi(c.Query("limit"))
		if err == nil {
			limit = parsed
		}
	}
	result, err := h.service.ListRuns(c.Request.Context(), limit)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h QuoteSyncHandler) ListRunItems(c *gin.Context) {
	runID, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.ListRunItems(c.Request.Context(), runID)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
