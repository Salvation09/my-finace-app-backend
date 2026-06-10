package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type PriceQuoteHandler struct {
	service application.PriceQuoteService
}

func NewPriceQuoteHandler(service application.PriceQuoteService) PriceQuoteHandler {
	return PriceQuoteHandler{service: service}
}

func (h PriceQuoteHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), repository.PriceQuoteFilters{
		AssetID: c.Query("asset_id"), Source: c.Query("source"),
		DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h PriceQuoteHandler) Create(c *gin.Context) {
	var input application.PriceQuoteInput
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
