package http

import (
	"log"
	stdhttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

type createIncidentRequest struct {
	ID        string `json:"id" binding:"required"`
	ServiceID string `json:"service_id" binding:"required"`
	Title     string `json:"title" binding:"required"`
}

type IncidentHandler struct {
	service *service.IncidentService
}

func NewIncidentHandler(
	service *service.IncidentService,
) *IncidentHandler {
	return &IncidentHandler{
		service: service,
	}
}

func (h *IncidentHandler) Create(c *gin.Context) {
	var req createIncidentRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.Set("error_code", "invalid_request")
		log.Printf("bind incident request failed: %v", err)
		c.JSON(
			stdhttp.StatusBadRequest,
			errorResponse{
				Code:    "invalid_request",
				Message: "invalid request body",
			},
		)
		return
	}

	incident := domain.Incident{
		ID:        req.ID,
		ServiceID: req.ServiceID,
		Title:     req.Title,
	}

	if err := h.service.CreateIncident(incident); err != nil {
		writeGinError(c, err)
		return
	}

	c.JSON(
		stdhttp.StatusCreated,
		gin.H{
			"id":         incident.ID,
			"service_id": incident.ServiceID,
			"title":      incident.Title,
		},
	)
}
