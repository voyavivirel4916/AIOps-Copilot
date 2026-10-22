package http

import (
	"encoding/json"
	stdhttp "net/http"
)

type healthResponse struct {
	Status string `json:"status"`
}

func HealthHandler(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(stdhttp.StatusOK)

	json.NewEncoder(w).Encode(healthResponse{
		Status: "ok",
	})
}
