package wallet

import (
	"net/http"

	"payments/internal/httpx"

	"github.com/gin-gonic/gin"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

func (h *Handler) Get(c *gin.Context) {
	userID := c.Query("user_id")
	if userID == "" {
		httpx.Fail(c, http.StatusBadRequest, "missing_user_id", "user_id is required")
		return
	}
	b, err := h.svc.Balance(c.Request.Context(), userID)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.OK(c, b)
}
