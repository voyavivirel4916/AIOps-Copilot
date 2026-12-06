package repository

import (
	"database/sql"
	"errors"
	"github.com/go-sql-driver/mysql"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

type MySQLIncidentRepository struct {
	db *sql.DB
}

func NewMySQLIncidentRepository(db *sql.DB) *MySQLIncidentRepository {
	return &MySQLIncidentRepository{db: db}
}

func (r *MySQLIncidentRepository) FindByID(id string) (domain.Incident, bool, error) {
	var incident domain.Incident
	err := r.db.QueryRow("SELECT id, service_id, title FROM incidents WHERE id = ?", id).
		Scan(&incident.ID, &incident.ServiceID, &incident.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Incident{}, false, nil
	}
	if err != nil {
		return domain.Incident{}, false, err
	}
	return incident, true, nil
}

func (r *MySQLIncidentRepository) CreateIfAbsent(i domain.Incident) (bool, error) {
	_, err := r.db.Exec("INSERT INTO incidents (id, service_id, title) VALUES (?, ?, ?)", i.ID, i.ServiceID, i.Title)
	if err == nil {
		return true, nil
	}
	var duplicate *mysql.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return false, nil
	}
	return false, err
}

func (r *MySQLIncidentRepository) Save(i domain.Incident) error {
	_, err := r.db.Exec(
		"INSERT INTO incidents (id, service_id, title) VALUES (?, ?, ?) "+
			"ON DUPLICATE KEY UPDATE service_id = ?, title = ?",
		i.ID, i.ServiceID, i.Title, i.ServiceID, i.Title,
	)
	return err
}

var _ domain.IncidentRepository = (*MySQLIncidentRepository)(nil)
