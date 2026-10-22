package domain

import "testing"

func TestNewDiagnosis(t *testing.T) {
	d, err := NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if d.ID != "diag-001" {
		t.Errorf("expected ID diag-001, got %s", d.ID)
	}

	if d.IncidentID != "inc-001" {
		t.Errorf("expected IncidentID inc-001, got %s", d.IncidentID)
	}

	if d.Status() != DiagnosisPending {
		t.Errorf("expected status pending, got %s", d.Status())
	}
}

func TestNewDiagnosisInvalidInput(t *testing.T) {
    tests := []struct {
        name       string
        id         string
        incidentID string
    }{
        {
            name:       "empty diagnosis id",
            id:         "",
            incidentID: "inc-001",
        },
        {
            name:       "empty incident id",
            id:         "diag-001",
            incidentID: "",
        },
        {
            name:       "both ids empty",
            id:         "",
            incidentID: "",
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            _, err := NewDiagnosis(tt.id, tt.incidentID)

            if err == nil {
                t.Fatal("expected error, got nil")
            }
        })
    }
}

func TestDiagnosisStart(t *testing.T) {
	d, err := NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ok := d.Start()

	if !ok {
		t.Fatal("expected Start to succeed")
	}

	if d.Status() != DiagnosisRunning {
		t.Errorf("expected running, got %s", d.Status())
	}
}

//表驱动测试
//pending才能start
func TestDiagnosisStartFromInvalidStatus(t *testing.T) {
	//测试用例先放进slice
	tests := []struct {
		name   string
		status DiagnosisStatus
	}{
		{
			name:   "running diagnosis cannot start again",
			status: DiagnosisRunning,
		},
		{
			name:   "completed diagnosis cannot start again",
			status: DiagnosisCompleted,
		},
		{
			name:   "failed diagnosis cannot start again",
			status: DiagnosisFailed,
		},
		{
    	name:   "unknown diagnosis status cannot start",
    	status: DiagnosisStatus("abc"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Diagnosis{
				ID:         "diag-001",
				IncidentID: "inc-001",
				status:     tt.status,
			}

			ok := d.Start()

			if ok {
				t.Errorf("expected Start to fail for status %s", tt.status)
			}

			if d.Status() != tt.status {
				t.Errorf(
					"expected status to remain %s, got %s",
					tt.status,
					d.Status(),
				)
			}
		})
	}
}

//必须是 running且result 不能为空，才能 completed
func TestDiagnosisComplete(t *testing.T) {
	d, err := NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !d.Start() {
		t.Fatal("expected Start to succeed")
	}

	ok := d.Complete("database connection exhausted")

	if !ok {
		t.Fatal("expected Complete to succeed")
	}

	if d.Status() != DiagnosisCompleted {
		t.Errorf("expected completed, got %s", d.Status())
	}

	if d.Result != "database connection exhausted" {
		t.Errorf("unexpected result: %s", d.Result)
	}
}

func TestDiagnosisCompleteWithEmptyResult(t *testing.T) {
	d, err := NewDiagnosis("diag-001", "inc-001")
	if err != nil {
		t.Fatal(err)
	}

	if !d.Start() {
		t.Fatal("expected Start to succeed")
	}

	ok := d.Complete("")

	if ok {
		t.Fatal("expected Complete to fail with empty result")
	}

	if d.Status() != DiagnosisRunning {
		t.Errorf("expected status to remain running, got %s", d.Status())
	}
}

