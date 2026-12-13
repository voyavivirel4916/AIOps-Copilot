package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/diagnostic"
	"log"
	"strings"
	"time"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

type DiagnosisService struct {
	incidentRepo    domain.IncidentRepository
	diagnosisRepo   domain.DiagnosisRepository
	executor        *executor.DiagnosisExecutor
	analyzer        diagnostic.Analyzer
	analysisTimeout time.Duration
	accept          func(context.Context, domain.Diagnosis) (bool, error)
}

func NewDiagnosisService(
	incidentRepo domain.IncidentRepository,
	diagnosisRepo domain.DiagnosisRepository,
	exec *executor.DiagnosisExecutor,
) *DiagnosisService {
	return &DiagnosisService{
		incidentRepo:    incidentRepo,
		diagnosisRepo:   diagnosisRepo,
		executor:        exec,
		analysisTimeout: 45 * time.Second,
	}
}

func NewDiagnosisServiceWithAnalyzer(
	incidentRepo domain.IncidentRepository,
	diagnosisRepo domain.DiagnosisRepository,
	exec *executor.DiagnosisExecutor,
	analyzer diagnostic.Analyzer,
) *DiagnosisService {
	svc := NewDiagnosisService(incidentRepo, diagnosisRepo, exec)
	svc.analyzer = analyzer
	return svc
}

func NewReliableDiagnosisService(incidents domain.IncidentRepository, diagnoses domain.DiagnosisRepository, analyzer diagnostic.Analyzer, accept func(context.Context, domain.Diagnosis) (bool, error)) *DiagnosisService {
	svc := NewDiagnosisServiceWithAnalyzer(incidents, diagnoses, nil, analyzer)
	svc.accept = accept
	return svc
}
func (s *DiagnosisService) CreateDiagnosis(id, incidentID string) (domain.Diagnosis, error) {
	return s.CreateDiagnosisWithLog(id, incidentID, "")
}
func (s *DiagnosisService) CreateDiagnosisWithLog(
	id, incidentID, logText string,
) (domain.Diagnosis, error) {
	if id == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}
	if incidentID == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "incident_id",
			Message: "cannot be empty",
		}
	}

	if len(logText) > 32768 {
		return domain.Diagnosis{}, domain.ValidationError{Field: "log_text", Message: "must be at most 32768 bytes"}
	}
	if s.analyzer != nil && strings.TrimSpace(logText) == "" {
		return domain.Diagnosis{}, domain.ValidationError{Field: "log_text", Message: "is required for model analysis"}
	}
	if s.analyzer == nil && logText != "" {
		return domain.Diagnosis{}, domain.DependencyError{Dependency: "diagnosis analyzer", Err: errors.New("model analysis is not configured")}
	}
	_, exists, err := s.incidentRepo.FindByID(incidentID)
	if err != nil {
		return domain.Diagnosis{}, domain.DependencyError{Dependency: "incident repository", Err: err}
	}
	if !exists {
		return domain.Diagnosis{},
			fmt.Errorf("incident %s: %w", incidentID, domain.ErrNotFound)
	}

	d, err := domain.NewDiagnosis(id, incidentID)
	if err != nil {
		return domain.Diagnosis{}, err
	}

	d.LogText = logText
	var created bool
	if s.accept != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		created, err = s.accept(ctx, d)
	} else {
		created, err = s.diagnosisRepo.CreateIfAbsent(d)
	}
	if err != nil {
		return domain.Diagnosis{}, domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}
	if !created {
		return domain.Diagnosis{},
			fmt.Errorf("diagnosis %s: %w", id, domain.ErrConflict)
	}

	if s.accept != nil {
		return d, nil
	}
	job := executor.DiagnosisJob{
		ID: id,
		Run: func(ctx context.Context) (string, error) {
			return s.runDiagnosis(ctx, id)
		},
		OnComplete: func(_ string, err error) {
			if err == nil {
				return
			}

			// Retry only the guarded failure transition. The first write may have committed.
			defer func() {
				if value := recover(); value != nil {
					executor.LogPanic(id, "channel.complete", value)
					if retryErr := s.failDiagnosis(id); retryErr != nil {
						log.Printf("diagnosis %s failure recovery failed: %v", id, retryErr)
					}
				}
			}()
			log.Printf("diagnosis %s execution failed: %v", id, err)

			if failErr := s.failDiagnosis(id); failErr != nil {
				log.Printf("failed to mark diagnosis %s as failed: %v", id, failErr)
			}
		},
	}

	if err := s.executor.Submit(context.Background(), job); err != nil {
		submitErr := domain.DependencyError{
			Dependency: "diagnosis executor",
			Err:        err,
		}
		if failErr := s.failDiagnosis(id); failErr != nil {
			return domain.Diagnosis{}, errors.Join(submitErr, failErr)
		}
		return domain.Diagnosis{}, submitErr
	}

	return d, nil
}

func (s *DiagnosisService) GetDiagnosis(
	id string,
) (domain.Diagnosis, error) {
	if id == "" {
		return domain.Diagnosis{}, domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}

	d, exists, err := s.diagnosisRepo.FindByID(id)
	if err != nil {
		return domain.Diagnosis{}, domain.DependencyError{Dependency: "diagnosis repository", Err: err}
	}
	if !exists {
		return domain.Diagnosis{},
			fmt.Errorf("diagnosis %s: %w", id, domain.ErrNotFound)
	}

	return d, nil
}

func (s *DiagnosisService) failDiagnosis(id string) error {
	d, exists, err := s.diagnosisRepo.FindByID(id)
	if err != nil {
		return domain.DependencyError{Dependency: "diagnosis repository", Err: err}
	}
	if !exists {
		return fmt.Errorf("find diagnosis %s to mark failed: %w", id, domain.ErrNotFound)
	}

	if !d.Fail() {
		return fmt.Errorf("cannot mark diagnosis %s as failed: %w", id, domain.ErrConflict)
	}

	if err := s.diagnosisRepo.Save(d); err != nil {
		return domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	return nil
}

func (s *DiagnosisService) runDiagnosis(ctx context.Context, id string) (string, error) {
	d, exists, err := s.diagnosisRepo.FindByID(id)
	if err != nil {
		return "", domain.DependencyError{Dependency: "diagnosis repository", Err: err}
	}
	if !exists {
		return "", fmt.Errorf(
			"diagnosis %s: %w", id, domain.ErrNotFound,
		)
	}

	if !d.Start() {
		return "", fmt.Errorf(
			"cannot start diagnosis %s: %w", id, domain.ErrConflict,
		)
	}
	if err := s.diagnosisRepo.Save(d); err != nil {
		return "", domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	// The legacy mode provides a fixed result when no analyzer is configured.
	result, err := s.Analyze(ctx, d.LogText)
	if err != nil {
		return "", err
	}

	if !d.Complete(result) {
		return "", fmt.Errorf(
			"cannot complete diagnosis %s: %w", id, domain.ErrConflict,
		)
	}
	if err := s.diagnosisRepo.Save(d); err != nil {
		return "", domain.DependencyError{
			Dependency: "diagnosis repository",
			Err:        err,
		}
	}

	return result, nil
}

func (s *DiagnosisService) Analyze(ctx context.Context, logText string) (string, error) {
	result := "database connection timeout"
	if s.analyzer != nil {
		analysisCtx, cancel := context.WithTimeout(ctx, s.analysisTimeout)
		defer cancel()
		report, err := s.analyzer.Analyze(analysisCtx, logText)
		if err == nil {
			err = analysisCtx.Err()
		}
		if err != nil {
			return "", fmt.Errorf("analyze diagnosis: %w", err)
		}
		if err := report.Validate(logText); err != nil {
			return "", fmt.Errorf("validate diagnosis: %w", err)
		}
		encoded, err := json.Marshal(report)
		if err != nil {
			return "", err
		}
		result = string(encoded)
	}

	return result, nil
}
