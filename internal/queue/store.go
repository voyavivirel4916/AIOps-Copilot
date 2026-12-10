package queue

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

// Store holds one outbox row for each accepted nonterminal diagnosis.
type Store struct {
	DB       *sql.DB
	Capacity int
}

func (s Store) Accept(ctx context.Context, d domain.Diagnosis) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT id FROM diagnosis_queue_capacity WHERE id=1 FOR UPDATE").Scan(&n); err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO diagnoses (id,incident_id,log_text) VALUES (?,?,NULLIF(?,''))", d.ID, d.IncidentID, d.LogText)
	var duplicate *mysql.MySQLError
	if errors.As(err, &duplicate) && duplicate.Number == 1062 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM diagnosis_outbox").Scan(&n); err != nil {
		return false, err
	}
	if n >= s.Capacity {
		return false, executor.ErrQueueFull
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO diagnosis_outbox (diagnosis_id,publish_at,available_at) VALUES (?,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))", d.ID); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

type ticket struct {
	id      string
	version int64
}

func (s Store) reserve(ctx context.Context) (ticket, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return ticket{}, err
	}
	defer tx.Rollback()
	var t ticket
	err = tx.QueryRowContext(ctx, `SELECT diagnosis_id,dispatch_version FROM diagnosis_outbox
 WHERE publish_at<=UTC_TIMESTAMP(6) AND available_at<=UTC_TIMESTAMP(6)
 AND (lease_until IS NULL OR lease_until<=UTC_TIMESTAMP(6))
 ORDER BY publish_at,diagnosis_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&t.id, &t.version)
	if err != nil {
		return ticket{}, err
	}
	t.version++
	_, err = tx.ExecContext(ctx, `UPDATE diagnosis_outbox SET dispatch_version=?,publish_at=UTC_TIMESTAMP(6)+INTERVAL 5 SECOND WHERE diagnosis_id=?`, t.version, t.id)
	if err != nil {
		return ticket{}, err
	}
	return t, tx.Commit()
}

func (s Store) published(ctx context.Context, t ticket) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE diagnosis_outbox SET publish_at=UTC_TIMESTAMP(6)+INTERVAL 90 SECOND WHERE diagnosis_id=? AND dispatch_version=?`, t.id, t.version)
	return err
}

type attempt struct {
	id, logs string
	version  int64
	number   int
}

func (s Store) claim(ctx context.Context, id string) (attempt, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return attempt{}, false, err
	}
	defer tx.Rollback()
	a := attempt{id: id}
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT execution_version,attempt,
 available_at<=UTC_TIMESTAMP(6) AND (lease_until IS NULL OR lease_until<=UTC_TIMESTAMP(6))
 FROM diagnosis_outbox WHERE diagnosis_id=? FOR UPDATE`, id).Scan(&a.version, &a.number, &ready)
	if errors.Is(err, sql.ErrNoRows) {
		return attempt{}, false, nil
	}
	if err != nil || !ready {
		return attempt{}, false, err
	}
	if a.number >= 3 {
		if _, err = tx.ExecContext(ctx, "UPDATE diagnoses SET status='failed',last_error='execution lease expired' WHERE id=?", id); err != nil {
			return attempt{}, false, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM diagnosis_outbox WHERE diagnosis_id=?", id); err != nil {
			return attempt{}, false, err
		}
		return attempt{}, false, tx.Commit()
	}
	a.version++
	a.number++
	if _, err = tx.ExecContext(ctx, `UPDATE diagnosis_outbox SET execution_version=?,attempt=?,lease_until=UTC_TIMESTAMP(6)+INTERVAL 60 SECOND WHERE diagnosis_id=?`, a.version, a.number, id); err != nil {
		return attempt{}, false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE diagnoses SET status='running' WHERE id=?", id); err != nil {
		return attempt{}, false, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(log_text,'') FROM diagnoses WHERE id=?", id).Scan(&a.logs); err != nil {
		return attempt{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return attempt{}, false, err
	}
	return a, true, nil
}

func (s Store) finish(ctx context.Context, a attempt, result string, analysisErr error) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT execution_version FROM diagnosis_outbox WHERE diagnosis_id=? AND execution_version=? AND lease_until>UTC_TIMESTAMP(6) FOR UPDATE`, a.id, a.version).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	status := "completed"
	var reason any
	if analysisErr != nil {
		result = ""
		status = "failed"
		reason = "analysis failed"
		if a.number < 3 {
			status = "pending"
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE diagnoses SET status=?,result=NULLIF(?,''),last_error=? WHERE id=?", status, result, reason, a.id); err != nil {
		return false, err
	}
	if status == "pending" {
		seconds := int64((time.Second * time.Duration(1<<(a.number-1))).Seconds())
		_, err = tx.ExecContext(ctx, `UPDATE diagnosis_outbox SET dispatch_version=dispatch_version+1,lease_until=NULL,
  available_at=UTC_TIMESTAMP(6)+INTERVAL ? SECOND,publish_at=UTC_TIMESTAMP(6)+INTERVAL ? SECOND WHERE diagnosis_id=?`, seconds, seconds, a.id)
	} else {
		_, err = tx.ExecContext(ctx, "DELETE FROM diagnosis_outbox WHERE diagnosis_id=?", a.id)
	}
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
