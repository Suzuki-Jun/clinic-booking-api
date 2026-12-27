package http

import (
	"net/http"

	domainauth "clinic-booking-api/internal/domain/auth"
	"github.com/gin-gonic/gin"
)

// NewRouter は Gin のルーターと全エンドポイントを構成して返す。
// 管理向けエンドポイント（/api/admin/*）には RequireAdmin ミドルウェアを適用する。
func NewRouter(
	ticketHandler *TicketHandler,
	sessionHandler *SessionHandler,
	tokenVerifier domainauth.TokenVerifier,
) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api")
	{
		// 患者向けエンドポイント（認証不要）
		api.GET("/queue/status", ticketHandler.GetQueueStatus)
		api.POST("/tickets", ticketHandler.RegisterTicket)
		api.GET("/tickets/:id", ticketHandler.GetTicket)
		api.POST("/tickets/:id/cancel", ticketHandler.CancelTicket)

		// 管理（受付スタッフ）向けエンドポイント（Firebase ID トークン + role=admin 必須）
		admin := api.Group("/admin", RequireAdmin(tokenVerifier))
		{
			admin.GET("/tickets", ticketHandler.ListAdminTickets)
			admin.POST("/tickets/next", ticketHandler.CallNextTicket)
			admin.PATCH("/tickets/:id/status", ticketHandler.UpdateTicketStatus)

			admin.GET("/sessions", sessionHandler.ListAdminSessions)
			admin.POST("/sessions/open", sessionHandler.OpenSession)
			admin.POST("/sessions/close", sessionHandler.CloseSession)
		}
	}

	return r
}
