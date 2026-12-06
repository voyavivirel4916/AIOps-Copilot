package repository

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"testing"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

func TestMySQLDiagnosisRoundTrip(t *testing.T) {
	db := openIncidentTestDB(t)
	repo := NewMySQLDiagnosisRepository(db)
	for _, id := range []string{"diag-001", "diag-002"} {
		d, found, err := repo.FindByID(id)
		if err != nil || !found {
			t.Fatalf("seed %s: found=%t err=%v", id, found, err)
		}
		if id == "diag-001" && (d.Status() != domain.DiagnosisCompleted || d.Result != "database connection timeout") {
			t.Fatalf("completed seed restored incorrectly: %+v", d)
		}
		if id == "diag-002" && (d.Status() != domain.DiagnosisPending || d.Result != "") {
			t.Fatalf("pending seed restored incorrectly: %+v", d)
		}
		t.Logf("seed %s: status=%s result=%q", id, d.Status(), d.Result)
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	id := "test-diag-" + hex.EncodeToString(token[:])
	d, err := domain.NewDiagnosis(id, "inc-002")
	if err != nil {
		t.Fatal(err)
	}
	d.LogText = "service=order-api i/o timeout"
	created, err := repo.CreateIfAbsent(d)
	if err != nil || !created {
		t.Fatalf("create: created=%t err=%v", created, err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM diagnoses WHERE id = ?", id); err != nil {
			t.Error(err)
		}
	})
	var result sql.NullString
	if err := db.QueryRow("SELECT result FROM diagnoses WHERE id = ?", id).Scan(&result); err != nil || result.Valid {
		t.Fatalf("pending result should be NULL: value=%+v err=%v", result, err)
	}
	created, err = repo.CreateIfAbsent(d)
	if err != nil || created {
		t.Fatalf("duplicate: created=%t err=%v", created, err)
	}
	if !d.Start() {
		t.Fatal("start rejected")
	}
	if err := repo.Save(d); err != nil {
		t.Fatal(err)
	}
	running, found, err := repo.FindByID(id)
	if err != nil || !found || running.Status() != domain.DiagnosisRunning {
		t.Fatalf("running read back: %+v found=%t err=%v", running, found, err)
	}
	if !d.Complete("round trip result") {
		t.Fatal("complete rejected")
	}
	if err := repo.Save(d); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(d); err != nil {
		t.Fatalf("repeated save: %v", err)
	}
	restored, found, err := repo.FindByID(id)
	if err != nil || !found || restored.Status() != domain.DiagnosisCompleted || restored.Result != d.Result || restored.LogText != d.LogText {
		t.Fatalf("completed read back: %+v found=%t err=%v", restored, found, err)
	}
	_, found, err = repo.FindByID(id + "-missing")
	if err != nil || found {
		t.Fatalf("missing: found=%t err=%v", found, err)
	}
	t.Log("pending NULL, duplicate ID, running, completed result, repeated save and missing ID verified")
}
