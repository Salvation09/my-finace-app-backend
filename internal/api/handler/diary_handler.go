package handler

import (
	"strconv"

	"my-finace-app-backend/internal/application"
	apierrors "my-finace-app-backend/internal/pkg/errors"
	"my-finace-app-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

type DiaryHandler struct {
	service application.DiaryService
}

func NewDiaryHandler(service application.DiaryService) DiaryHandler {
	return DiaryHandler{service: service}
}

func (h DiaryHandler) List(c *gin.Context) {
	result, err := h.service.List(c.Request.Context(), application.DiaryListFilters{
		DateFrom: c.Query("date_from"), DateTo: c.Query("date_to"),
		Tag: c.Query("tag"), Keyword: c.Query("keyword"), PeriodType: c.Query("period_type"),
		Limit: parseQueryInt(c.Query("limit"), 20), Offset: parseQueryInt(c.Query("offset"), 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DiaryHandler) Create(c *gin.Context) {
	var input application.DiaryInput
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

func (h DiaryHandler) Get(c *gin.Context) {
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

func (h DiaryHandler) Update(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	var input application.DiaryInput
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

func (h DiaryHandler) Delete(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	result, err := h.service.Delete(c.Request.Context(), id)
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func (h DiaryHandler) UploadAttachment(c *gin.Context) {
	id, ok := parseID(c)
	if !ok {
		return
	}
	h.upload(c, &id)
}

func (h DiaryHandler) UploadTemporaryAttachment(c *gin.Context) {
	h.upload(c, nil)
}

func (h DiaryHandler) upload(c *gin.Context, entryID *uint64) {
	header, err := c.FormFile("file")
	if err != nil {
		writeError(c, apierrors.New("REVIEW_DIARY_ATTACHMENT_REQUIRED", "请选择要上传的图片"))
		return
	}
	file, err := header.Open()
	if err != nil {
		writeError(c, err)
		return
	}
	defer file.Close()
	result, err := h.service.UploadAttachment(c.Request.Context(), application.DiaryAttachmentInput{
		EntryID: entryID, OriginalName: header.Filename, ContentType: header.Header.Get("Content-Type"),
		Size: header.Size, Reader: file,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	response.OK(c, result)
}

func parseQueryInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
