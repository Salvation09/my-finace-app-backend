package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type AssetHandler struct {
	service application.AssetService
}

func NewAssetHandler(service application.AssetService) AssetHandler {
	return AssetHandler{service: service}
}

func (h AssetHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), repository.AssetFilters{
		Keyword:    c.Query("keyword"),
		AssetClass: c.Query("asset_class"),
		Market:     c.Query("market"),
		Status:     c.Query("status"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h AssetHandler) Get(c *gin.Context) {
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

func (h AssetHandler) Create(c *gin.Context) {
	var input application.AssetInput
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

func (h AssetHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.AssetInput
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

func (h AssetHandler) SetStatus(c *gin.Context, status string) {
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
