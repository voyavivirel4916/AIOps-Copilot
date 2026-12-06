package domain

import "testing"

func TestRestoreDiagnosis(t *testing.T) {
	for _, status := range []DiagnosisStatus{DiagnosisPending, DiagnosisRunning, DiagnosisCompleted, DiagnosisFailed} {
		result := ""
		if status == DiagnosisCompleted {
			result = "database connection timeout"
		}
		d, err := RestoreDiagnosis("diag-001", "inc-002", status, result)
		if err != nil || d.ID != "diag-001" || d.IncidentID != "inc-002" || d.Status() != status || d.Result != result {
			t.Fatalf("restore %s: diagnosis=%+v error=%v", status, d, err)
		}
	}
	cases := []struct {
		id, incident string
		status       DiagnosisStatus
		result       string
	}{
		{"", "inc-002", DiagnosisPending, ""},
		{"diag-001", "", DiagnosisPending, ""},
		{"diag-001", "inc-002", "unknown", ""},
		{"diag-001", "inc-002", DiagnosisCompleted, ""},
	}
	for _, tc := range cases {
		if _, err := RestoreDiagnosis(tc.id, tc.incident, tc.status, tc.result); err == nil {
			t.Fatalf("expected invalid stored fields to be rejected: %+v", tc)
		}
	}
}
