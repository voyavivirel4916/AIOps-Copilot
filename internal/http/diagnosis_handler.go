package http

import (
	stdhttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

type DiagnosisHandler struct {
	service *service.DiagnosisService
}

type createDiagnosisRequest struct {
	ID         string `json:"id" binding:"required"`
	IncidentID string `json:"incident_id" binding:"required"`
}

func NewDiagnosisHandler(
	svc *service.DiagnosisService,
) *DiagnosisHandler {
	return &DiagnosisHandler{service: svc}
}

func (h *DiagnosisHandler) Create(c *gin.Context) {
	var req createDiagnosisRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.Set("error_code", "invalid_request")
		c.JSON(stdhttp.StatusBadRequest, errorResponse{
			Code:    "invalid_request",
			Message: "invalid request body",
		})
		return
	}

	d, err := h.service.CreateDiagnosis(req.ID, req.IncidentID)
	if err != nil {
		writeGinError(c, err)
		return
	}

	c.JSON(stdhttp.StatusAccepted, gin.H{
		"id":          d.ID,
		"incident_id": d.IncidentID,
		"status":      d.Status(),
	})
}

func (h *DiagnosisHandler) Get(c *gin.Context) {
	id := c.Param("id")

	d, err := h.service.GetDiagnosis(id)
	if err != nil {
		writeGinError(c, err)
		return
	}

	c.JSON(stdhttp.StatusOK, gin.H{
		"id":          d.ID,
		"incident_id": d.IncidentID,
		"status":      d.Status(),
		"result":      d.Result,
	})
}
