package http

import (
	"context"
	"errors"
	"io"
	"net/http"

	appticket "clinic-booking-api/internal/application/ticket"
	"github.com/gin-gonic/gin"
)

// TicketUseCase は HTTP ハンドラーが必要とするチケットユースケースの抽象。
type TicketUseCase interface {
	GetQueueStatus(ctx context.Context, rawSession string) (appticket.QueueStatusOutput, error)
	Register(ctx context.Context, input appticket.RegisterInput) (appticket.TicketDetailOutput, error)
	GetByID(ctx context.Context, rawID string) (appticket.TicketDetailOutput, error)
	Cancel(ctx context.Context, rawID string) (appticket.TicketOutput, error)
	ListAdmin(ctx context.Context, input appticket.ListAdminInput) (appticket.AdminTicketListOutput, error)
	CallNext(ctx context.Context, input appticket.CallNextInput) (appticket.TicketOutput, error)
	UpdateStatus(ctx context.Context, input appticket.UpdateStatusInput) (appticket.TicketOutput, error)
}

// TicketHandler は順番待ちAPIの Gin ハンドラー群を提供する。
type TicketHandler struct {
	useCase TicketUseCase
}

// NewTicketHandler は TicketHandler を生成する。
func NewTicketHandler(useCase TicketUseCase) *TicketHandler {
	return &TicketHandler{useCase: useCase}
}

type registerTicketRequest struct {
	PatientID string `json:"patient_id"`
	Session   string `json:"session"`
}

type callNextTicketRequest struct {
	Session string `json:"session"`
}

type updateStatusRequest struct {
	Status string `json:"status"`
}

// GetQueueStatus は GET /api/queue/status を処理する。
func (h *TicketHandler) GetQueueStatus(c *gin.Context) {
	out, err := h.useCase.GetQueueStatus(c.Request.Context(), c.Query("session"))
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toQueueStatusResponse(out))
}

// RegisterTicket は POST /api/tickets を処理する。
func (h *TicketHandler) RegisterTicket(c *gin.Context) {
	var req registerTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "リクエストJSONの形式が不正です")
		return
	}

	out, err := h.useCase.Register(c.Request.Context(), appticket.RegisterInput{
		PatientID: req.PatientID,
		Session:   req.Session,
	})
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusCreated, toTicketDetailResponse(out))
}

// GetTicket は GET /api/tickets/:id を処理する。
func (h *TicketHandler) GetTicket(c *gin.Context) {
	out, err := h.useCase.GetByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTicketDetailResponse(out))
}

// CancelTicket は POST /api/tickets/:id/cancel を処理する。
func (h *TicketHandler) CancelTicket(c *gin.Context) {
	out, err := h.useCase.Cancel(c.Request.Context(), c.Param("id"))
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTicketResponse(out))
}

// ListAdminTickets は GET /api/admin/tickets を処理する。
func (h *TicketHandler) ListAdminTickets(c *gin.Context) {
	out, err := h.useCase.ListAdmin(c.Request.Context(), appticket.ListAdminInput{
		Date:    c.Query("date"),
		Session: c.Query("session"),
		Status:  c.Query("status"),
	})
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAdminTicketListResponse(out))
}

// CallNextTicket は POST /api/admin/tickets/next を処理する。
func (h *TicketHandler) CallNextTicket(c *gin.Context) {
	var req callNextTicketRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "リクエストJSONの形式が不正です")
			return
		}
	}
	session := req.Session
	if session == "" {
		session = c.Query("session")
	}

	out, err := h.useCase.CallNext(c.Request.Context(), appticket.CallNextInput{
		Session: session,
	})
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTicketResponse(out))
}

// UpdateTicketStatus は PATCH /api/admin/tickets/:id/status を処理する。
func (h *TicketHandler) UpdateTicketStatus(c *gin.Context) {
	var req updateStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "リクエストJSONの形式が不正です")
		return
	}

	out, err := h.useCase.UpdateStatus(c.Request.Context(), appticket.UpdateStatusInput{
		TicketID: c.Param("id"),
		Status:   req.Status,
	})
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toTicketResponse(out))
}
