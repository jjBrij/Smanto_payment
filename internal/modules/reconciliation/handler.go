package reconciliation

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"payments/internal/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

func (h *Handler) ListExceptions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	ex, err := h.svc.List(c.Request.Context(), c.Query("status"), limit)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": ex})
}

var _ = http.StatusOK
