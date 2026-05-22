package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type ChannelHandler struct {
	service application.ChannelService
}

func NewChannelHandler(service application.ChannelService) ChannelHandler {
	return ChannelHandler{service: service}
}

func (h ChannelHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h ChannelHandler) Create(c *gin.Context) {
	var input application.ChannelInput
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

func (h ChannelHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.ChannelInput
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

func (h ChannelHandler) SetEnabled(c *gin.Context, enabled bool) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.SetEnabled(c.Request.Context(), id, enabled)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}
