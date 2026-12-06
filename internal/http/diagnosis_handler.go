package http

import (
	"encoding/json"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/diagnostic"
	stdhttp "net/http"

	"github.com/gin-gonic/gin"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

type DiagnosisHandler struct {
	service *service.DiagnosisService
}

type createDiagnosisRequest struct {
	LogText    string `json:"log_text"`
	ID         string `json:"id" binding:"required"`
	IncidentID string `json:"incident_id" binding:"required"`
}

func NewDiagnosisHandler(
	svc *service.DiagnosisService,
) *DiagnosisHandler {
	return &DiagnosisHandler{service: svc}
}

func (h *DiagnosisHandler) Create(c *gin.Context) {
	c.Request.Body = stdhttp.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	var req createDiagnosisRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.Set("error_code", "invalid_request")
		c.JSON(stdhttp.StatusBadRequest, errorResponse{
			Code:    "invalid_request",
			Message: "invalid request body",
		})
		return
	}

	d, err := h.service.CreateDiagnosisWithLog(req.ID, req.IncidentID, req.LogText)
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

	var report *diagnostic.Report
	if d.LogText != "" && d.Result != "" {
		report = &diagnostic.Report{}
		if err := json.Unmarshal([]byte(d.Result), report); err != nil {
			writeGinError(c, err)
			return
		}
	}
	c.JSON(stdhttp.StatusOK, gin.H{
		"report":      report,
		"id":          d.ID,
		"incident_id": d.IncidentID,
		"status":      d.Status(),
		"result":      d.Result,
	})
}
