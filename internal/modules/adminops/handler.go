package adminops

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"payments/internal/httpx"
)

type Handler struct{}

func NewHandler() *Handler { return &Handler{} }

// GET /v1/admin/reconciliation/exceptions placeholder (see reconciliation.Handler)
func (h *Handler) Ping(c *gin.Context) { httpx.OK(c, gin.H{"ok": true}) }

var _ = http.StatusOK
