package repository

import (
	"crypto/rand"

	"encoding/hex"
	"errors"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"

	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestMySQLIncidentLookup(t *testing.T) {
	db := openIncidentTestDB(t)
	repo := NewMySQLIncidentRepository(db)
	got, found, err := repo.FindByID("inc-002")
	if err != nil || !found || got.ID != "inc-002" || got.ServiceID != "svc-001" || got.Title != "database timeout" {
		t.Fatalf("seed lookup: incident=%+v found=%t err=%v", got, found, err)
	}
	t.Logf("seed lookup: %+v found=%t", got, found)
	_, found, err = repo.FindByID("missing-day2-seed-check")
	if err != nil || found {
		t.Fatalf("missing lookup: found=%t err=%v", found, err)
	}
	t.Log("missing lookup: found=false err=nil")
}

func TestMySQLIncidentCreateIfAbsent(t *testing.T) {
	db := openIncidentTestDB(t)
	repo := NewMySQLIncidentRepository(db)
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		t.Fatal(err)
	}
	i := domain.Incident{ID: "test-" + hex.EncodeToString(token[:]), ServiceID: "svc-001", Title: "write check"}
	created, err := repo.CreateIfAbsent(i)
	if err != nil || !created {
		t.Fatalf("insert: created=%t err=%v", created, err)
	}
	firstID := i.ID
	t.Cleanup(func() {
		if _, err := db.Exec("DELETE FROM incidents WHERE id = ?", firstID); err != nil {
			t.Error(err)
		}
	})
	got, found, err := repo.FindByID(i.ID)
	if err != nil || !found || got != i {
		t.Fatalf("read back: %+v found=%t err=%v", got, found, err)
	}
	created, err = repo.CreateIfAbsent(i)
	if created || err != nil {
		t.Fatalf("duplicate: created=%t err=%v", created, err)
	}
	i.ID += "-fk"
	i.ServiceID = "missing-" + hex.EncodeToString(token[:])
	created, err = repo.CreateIfAbsent(i)
	var dbErr *mysql.MySQLError
	if created || !errors.As(err, &dbErr) || dbErr.Number != 1452 {
		t.Fatalf("foreign key: created=%t err=%v", created, err)
	}
	t.Log("insert and read back OK; duplicate returned false,nil; missing service returned foreign-key error")
}
