package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

type MySQLDiagnosisRepository struct {
	db *sql.DB
}

func NewMySQLDiagnosisRepository(db *sql.DB) *MySQLDiagnosisRepository {
	return &MySQLDiagnosisRepository{db: db}
}

func (r *MySQLDiagnosisRepository) FindByID(id string) (domain.Diagnosis, bool, error) {
	var incidentID string
	var status domain.DiagnosisStatus
	var result, logText sql.NullString
	err := r.db.QueryRow(
		"SELECT incident_id, status, result, log_text FROM diagnoses WHERE id = ?", id,
	).Scan(&incidentID, &status, &result, &logText)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Diagnosis{}, false, nil
	}
	if err != nil {
		return domain.Diagnosis{}, false, err
	}
	d, err := domain.RestoreDiagnosis(id, incidentID, status, result.String)
	if err != nil {
		return domain.Diagnosis{}, false, err
	}
	d.LogText = logText.String
	return d, true, nil
}

func (r *MySQLDiagnosisRepository) CreateIfAbsent(d domain.Diagnosis) (bool, error) {
	if _, err := domain.RestoreDiagnosis(d.ID, d.IncidentID, d.Status(), d.Result); err != nil {
		return false, err
	}
	_, err := r.db.Exec(
		"INSERT INTO diagnoses (id, incident_id, status, result, log_text) VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''))",
		d.ID, d.IncidentID, d.Status(), d.Result, d.LogText,
	)
	if err == nil {
		return true, nil
	}
	var dbErr *mysql.MySQLError
	if errors.As(err, &dbErr) && dbErr.Number == 1062 {
		return false, nil
	}
	return false, err
}

// Save preserves the existing repository contract: insert or replace stored fields.
func (r *MySQLDiagnosisRepository) Save(d domain.Diagnosis) error {
	if _, err := domain.RestoreDiagnosis(d.ID, d.IncidentID, d.Status(), d.Result); err != nil {
		return err
	}
	_, err := r.db.Exec(
		"INSERT INTO diagnoses (id, incident_id, status, result, log_text) VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, '')) "+
			"ON DUPLICATE KEY UPDATE incident_id = ?, status = ?, result = NULLIF(?, ''), log_text = NULLIF(?, '')",
		d.ID, d.IncidentID, d.Status(), d.Result, d.LogText, d.IncidentID, d.Status(), d.Result, d.LogText,
	)
	return err
}

var _ domain.DiagnosisRepository = (*MySQLDiagnosisRepository)(nil)

// FailInterrupted is called before starting workers in a single-instance deployment.
func (r *MySQLDiagnosisRepository) FailInterrupted(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx,
		"UPDATE diagnoses SET status = ? WHERE status IN (?, ?)",
		domain.DiagnosisFailed, domain.DiagnosisPending, domain.DiagnosisRunning,
	)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
