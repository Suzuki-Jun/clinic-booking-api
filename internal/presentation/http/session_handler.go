package http

import (
	"context"
	"net/http"

	appsession "clinic-booking-api/internal/application/session"
	"github.com/gin-gonic/gin"
)

// SessionUseCase は HTTP ハンドラーが必要とする診療区分ユースケースの抽象。
type SessionUseCase interface {
	ListByDate(ctx context.Context, rawDate string) (appsession.SessionListOutput, error)
	Open(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error)
	Close(ctx context.Context, rawSessionType string) (appsession.SessionOutput, error)
}

// SessionHandler は診療区分の受付開閉 API の Gin ハンドラー群を提供する。
type SessionHandler struct {
	useCase SessionUseCase
}

// NewSessionHandler は SessionHandler を生成する。
func NewSessionHandler(useCase SessionUseCase) *SessionHandler {
	return &SessionHandler{useCase: useCase}
}

type sessionActionRequest struct {
	Session string `json:"session"`
}

// ListAdminSessions は GET /api/admin/sessions を処理する。
func (h *SessionHandler) ListAdminSessions(c *gin.Context) {
	out, err := h.useCase.ListByDate(c.Request.Context(), c.Query("date"))
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toAdminSessionListResponse(out))
}

// OpenSession は POST /api/admin/sessions/open を処理する。
func (h *SessionHandler) OpenSession(c *gin.Context) {
	var req sessionActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "リクエストJSONの形式が不正です")
		return
	}

	out, err := h.useCase.Open(c.Request.Context(), req.Session)
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toSessionResponse(out))
}

// CloseSession は POST /api/admin/sessions/close を処理する。
func (h *SessionHandler) CloseSession(c *gin.Context) {
	var req sessionActionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "リクエストJSONの形式が不正です")
		return
	}

	out, err := h.useCase.Close(c.Request.Context(), req.Session)
	if err != nil {
		writeDomainError(c, err)
		return
	}
	c.JSON(http.StatusOK, toSessionResponse(out))
}
