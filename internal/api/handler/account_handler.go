package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
)

type AccountHandler struct {
	service application.AccountService
}

func NewAccountHandler(service application.AccountService) AccountHandler {
	return AccountHandler{service: service}
}

func (h AccountHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), repository.AccountFilters{
		OwnerID:     c.Query("owner_id"),
		ChannelID:   c.Query("channel_id"),
		AccountType: c.Query("account_type"),
		Status:      c.Query("status"),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h AccountHandler) Get(c *gin.Context) {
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

func (h AccountHandler) Create(c *gin.Context) {
	var input application.AccountInput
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

func (h AccountHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.AccountInput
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

func (h AccountHandler) SetStatus(c *gin.Context, status string) {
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
