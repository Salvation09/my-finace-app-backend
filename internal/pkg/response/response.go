package response

import (
	"net/http"

	apierrors "my-finace-app-backend/internal/pkg/errors"

	"github.com/gin-gonic/gin"
)

type Body struct {
	Code    any    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Body{
		Code:    0,
		Message: "ok",
		Data:    data,
	})
}

func Error(c *gin.Context, status int, err error) {
	body := Body{
		Code:    "INTERNAL_ERROR",
		Message: "系统异常",
		Data:    nil,
	}

	if apiErr, ok := err.(apierrors.APIError); ok {
		body.Code = apiErr.Code
		body.Message = apiErr.Message
	}

	c.JSON(status, body)
}
