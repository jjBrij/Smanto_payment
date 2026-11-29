package refunds

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"payments/internal/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

type createReq struct {
	PaymentID  string `json:"payment_id" binding:"required,uuid"`
	Amount     int64  `json:"amount_minor" binding:"required,gt=0"`
	RequestKey string `json:"request_key" binding:"required"`
	Reason     string `json:"reason"`
}

func (h *Handler) Create(c *gin.Context) {
	var req createReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	pid, _ := uuid.Parse(req.PaymentID)
	r, err := h.svc.Create(c.Request.Context(), CreateRequest{
		PaymentID: pid, AmountMinor: req.Amount, RequestKey: req.RequestKey, Reason: req.Reason,
	})
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.Created(c, r)
}
