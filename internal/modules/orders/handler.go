package orders

import (
	"net/http"
	"payments/internal/httpx"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

type createReq struct {
	UserID     string `json:"user_id" binding:"required,uuid"`
	MerchantID string `json:"merchant_id" binding:"required,uuid"`
	Amount     int64  `json:"amount_minor" binding:"required,gt=0"`
	Currency   string `json:"currency" binding:"required,len=3"`
}

func (h *Handler) Create(c *gin.Context) {
	var req createReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	uid, _ := uuid.Parse(req.UserID)
	mid, _ := uuid.Parse(req.MerchantID)
	o, err := h.svc.Create(c.Request.Context(), uid, mid, req.Amount, req.Currency)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.Created(c, o)
}
