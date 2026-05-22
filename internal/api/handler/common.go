package handler

import (
	"net/http"
	"strconv"
	"strings"

	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

func bindJSON(c *gin.Context, target any) bool {
	if err := c.ShouldBindJSON(target); err != nil {
		response.Error(c, http.StatusBadRequest, apierrors.New("REQUEST_INVALID", "请求参数格式错误"))
		return false
	}
	return true
}

func parseID(c *gin.Context) (uint64, bool) {
	return parseParamID(c, "id")
}

func parseParamID(c *gin.Context, name string) (uint64, bool) {
	value, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || value == 0 {
		response.Error(c, http.StatusBadRequest, apierrors.New("ID_INVALID", "ID 参数错误"))
		return 0, false
	}
	return value, true
}

func writeError(c *gin.Context, err error) {
	if apiErr, ok := err.(apierrors.APIError); ok {
		status := http.StatusBadRequest
		switch {
		case strings.Contains(apiErr.Code, "NOT_FOUND"):
			status = http.StatusNotFound
		case strings.Contains(apiErr.Code, "DUPLICATED"):
			status = http.StatusConflict
		}
		response.Error(c, status, apiErr)
		return
	}
	response.Error(c, http.StatusInternalServerError, err)
}
