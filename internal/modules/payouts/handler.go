package payouts

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"payments/internal/httpx"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc} }

type createBatchReq struct {
	BatchKey string    `json:"batch_key" binding:"required"`
	Cutoff   time.Time `json:"cutoff"`
}

func (h *Handler) CreateBatch(c *gin.Context) {
	var req createBatchReq
	if err := c.ShouldBindJSON(&req); err != nil {
		httpx.Fail(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if req.Cutoff.IsZero() {
		req.Cutoff = time.Now().UTC()
	}
	id, err := h.svc.CreateBatch(c.Request.Context(), req.BatchKey, req.Cutoff)
	if err != nil {
		httpx.FailFrom(c, err)
		return
	}
	httpx.Created(c, gin.H{"batch_id": id})
}
