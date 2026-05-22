package handler

import (
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type TagHandler struct {
	service application.TagService
}

func NewTagHandler(service application.TagService) TagHandler {
	return TagHandler{service: service}
}

func (h TagHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h TagHandler) Create(c *gin.Context) {
	var input application.TagInput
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

func (h TagHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.TagInput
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

func (h TagHandler) SetEnabled(c *gin.Context, enabled bool) {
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
