package httpx

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	apperr "payments/internal/errors"
)

type ErrBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func OK(c *gin.Context, v any)      { c.JSON(http.StatusOK, v) }
func Created(c *gin.Context, v any) { c.JSON(http.StatusCreated, v) }

func Fail(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"error": ErrBody{Code: code, Message: msg}})
}

// FailFrom maps an internal error to an HTTP response.
func FailFrom(c *gin.Context, err error) {
	var ae *apperr.AppError
	if errors.As(err, &ae) {
		switch ae.Code {
		case apperr.CodeInvalidRequest:
			Fail(c, http.StatusBadRequest, string(ae.Code), ae.Message)
		case apperr.CodeNotFound:
			Fail(c, http.StatusNotFound, string(ae.Code), ae.Message)
		case apperr.CodeConflict:
			Fail(c, http.StatusConflict, string(ae.Code), ae.Message)
		case apperr.CodeUnauthorized:
			Fail(c, http.StatusUnauthorized, string(ae.Code), ae.Message)
		case apperr.CodeForbidden:
			Fail(c, http.StatusForbidden, string(ae.Code), ae.Message)
		default:
			Fail(c, http.StatusInternalServerError, string(ae.Code), ae.Message)
		}
		return
	}
	Fail(c, http.StatusInternalServerError, "internal", err.Error())
}
