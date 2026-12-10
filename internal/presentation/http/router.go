package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// NewRouter は Gin のルーターと全エンドポイントを構成して返す。
func NewRouter(ticketHandler *TicketHandler) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	api := r.Group("/api")
	{
		// 患者向けエンドポイント
		api.GET("/queue/status", ticketHandler.GetQueueStatus)
		api.POST("/tickets", ticketHandler.RegisterTicket)
		api.GET("/tickets/:id", ticketHandler.GetTicket)
		api.POST("/tickets/:id/cancel", ticketHandler.CancelTicket)

		// 管理（受付スタッフ）向けエンドポイント
		admin := api.Group("/admin")
		{
			admin.GET("/tickets", ticketHandler.ListAdminTickets)
			admin.POST("/tickets/next", ticketHandler.CallNextTicket)
			admin.PATCH("/tickets/:id/status", ticketHandler.UpdateTicketStatus)
		}
	}

	return r
}
