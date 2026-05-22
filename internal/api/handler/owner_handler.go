package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type OwnerHandler struct {
	service application.OwnerService
}

func NewOwnerHandler(service application.OwnerService) OwnerHandler {
	return OwnerHandler{service: service}
}

func (h OwnerHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h OwnerHandler) Create(c *gin.Context) {
	var input application.OwnerInput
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

func (h OwnerHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.OwnerInput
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

func (h OwnerHandler) SetEnabled(c *gin.Context, enabled bool) {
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
