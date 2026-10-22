package domain

import (
	"encoding/json"
	"testing"
)

func TestDiagnosisStatusJSON(t *testing.T) {
	type diagnosisDTO struct {
		Status DiagnosisStatus `json:"status"`
	}

	input := diagnosisDTO{
		Status: DiagnosisRunning,
	}

	data, err := json.Marshal(input) //Go 数据 → JSON
	if err != nil {
		t.Fatalf("unexpected marshal error: %v", err)
	}

	expected := `{"status":"running"}`

	if string(data) != expected {
		t.Errorf("expected %s, got %s", expected, string(data))
	}
}

func TestDiagnosisStatusJSONUnmarshal(t *testing.T) {
	type diagnosisDTO struct {
		Status DiagnosisStatus `json:"status"`
	}

	raw := []byte(`{"status":"completed"}`)

	var dto diagnosisDTO

	err := json.Unmarshal(raw, &dto) //JSON → Go 数据
	if err != nil {
		t.Fatalf("unexpected unmarshal error: %v", err)
	}

	if dto.Status != DiagnosisCompleted {
		t.Errorf("expected completed, got %s", dto.Status)
	}
}
