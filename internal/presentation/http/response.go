package http

import (
	"errors"
	"net/http"
	"time"

	appticket "clinic-booking-api/internal/application/ticket"
	domainticket "clinic-booking-api/internal/domain/ticket"
	"github.com/gin-gonic/gin"
)

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

type ticketResponse struct {
	ID           string `json:"id"`
	QueueDate    string `json:"queue_date"`
	TicketNumber int    `json:"ticket_number"`
	PatientID    string `json:"patient_id"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type ticketDetailResponse struct {
	ID           string `json:"id"`
	QueueDate    string `json:"queue_date"`
	TicketNumber int    `json:"ticket_number"`
	PatientID    string `json:"patient_id"`
	Status       string `json:"status"`
	AheadCount   int    `json:"ahead_count"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type queueStatusResponse struct {
	QueueDate      string `json:"queue_date"`
	WaitingCount   int    `json:"waiting_count"`
	CurrentNumber  *int   `json:"current_number"`
	CallingNumbers []int  `json:"calling_numbers"`
}

type adminTicketListResponse struct {
	QueueDate string           `json:"queue_date"`
	Tickets   []ticketResponse `json:"tickets"`
}

func toTicketResponse(o appticket.TicketOutput) ticketResponse {
	return ticketResponse{
		ID:           o.ID,
		QueueDate:    o.QueueDate,
		TicketNumber: o.TicketNumber,
		PatientID:    o.PatientID,
		Status:       o.Status,
		CreatedAt:    o.CreatedAt.Format(time.RFC3339),
		UpdatedAt:    o.UpdatedAt.Format(time.RFC3339),
	}
}

func toTicketDetailResponse(o appticket.TicketDetailOutput) ticketDetailResponse {
	return ticketDetailResponse{
		ID:           o.ID,
		QueueDate:    o.QueueDate,
		TicketNumber: o.TicketNumber,
		PatientID:    o.PatientID,
		Status:       o.Status,
		AheadCount:   o.AheadCount,
		CreatedAt:    o.CreatedAt.Format(time.RFC3339),
		UpdatedAt:    o.UpdatedAt.Format(time.RFC3339),
	}
}

func toQueueStatusResponse(o appticket.QueueStatusOutput) queueStatusResponse {
	calling := o.CallingNumbers
	if calling == nil {
		calling = []int{}
	}
	return queueStatusResponse{
		QueueDate:      o.QueueDate,
		WaitingCount:   o.WaitingCount,
		CurrentNumber:  o.CurrentNumber,
		CallingNumbers: calling,
	}
}

func toAdminTicketListResponse(o appticket.AdminTicketListOutput) adminTicketListResponse {
	items := make([]ticketResponse, 0, len(o.Tickets))
	for _, tk := range o.Tickets {
		items = append(items, toTicketResponse(tk))
	}
	return adminTicketListResponse{
		QueueDate: o.QueueDate,
		Tickets:   items,
	}
}

func writeError(c *gin.Context, status int, code, message string) {
	c.JSON(status, errorResponse{
		Error: errorBody{
			Code:    code,
			Message: message,
		},
	})
}

func writeDomainError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, domainticket.ErrInvalidTicketID):
		writeError(c, http.StatusBadRequest, "INVALID_TICKET_ID", err.Error())
	case errors.Is(err, domainticket.ErrInvalidQueueDate):
		writeError(c, http.StatusBadRequest, "INVALID_QUEUE_DATE", err.Error())
	case errors.Is(err, domainticket.ErrInvalidTicketNumber):
		writeError(c, http.StatusBadRequest, "INVALID_TICKET_NUMBER", err.Error())
	case errors.Is(err, domainticket.ErrInvalidPatientID):
		writeError(c, http.StatusBadRequest, "INVALID_PATIENT_ID", err.Error())
	case errors.Is(err, domainticket.ErrInvalidStatus):
		writeError(c, http.StatusBadRequest, "INVALID_STATUS", err.Error())
	case errors.Is(err, domainticket.ErrTicketNotFound):
		writeError(c, http.StatusNotFound, "TICKET_NOT_FOUND", err.Error())
	case errors.Is(err, domainticket.ErrNoWaitingTickets):
		writeError(c, http.StatusNotFound, "NO_WAITING_TICKETS", err.Error())
	case errors.Is(err, domainticket.ErrDuplicateActiveTicket):
		writeError(c, http.StatusConflict, "DUPLICATE_ACTIVE_TICKET", err.Error())
	case errors.Is(err, domainticket.ErrInvalidStatusTransition):
		writeError(c, http.StatusConflict, "INVALID_STATUS_TRANSITION", err.Error())
	default:
		_ = c.Error(err)
		writeError(c, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "サーバー内部エラーが発生しました")
	}
}
