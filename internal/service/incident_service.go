package service

import (
	"fmt"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
)

type IncidentService struct {
	repo domain.IncidentRepository
}

// 构造函数，最简单的依赖注入，目标是让依赖可以替换
func NewIncidentService(
	repo domain.IncidentRepository,
) *IncidentService {
	return &IncidentService{
		repo: repo,
	}
}

func (s *IncidentService) GetIncident(
	id string,
) (domain.Incident, error) {

	if id == "" {
		return domain.Incident{}, domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}

	incident, ok, err := s.repo.FindByID(id)
	if err != nil {
		return domain.Incident{}, domain.DependencyError{Dependency: "incident repository", Err: err}
	}

	if !ok {
		// %w保留ErrNotFound错误链，使上层仍可用errors.Is识别原始错误。
		return domain.Incident{},
			fmt.Errorf(
				"get incident %s: %w",
				id,
				domain.ErrNotFound,
			)
	}

	return incident, nil
}

func (s *IncidentService) CreateIncident(
	incident domain.Incident,
) error {
	//id为空
	if incident.ID == "" {
		return domain.ValidationError{
			Field:   "id",
			Message: "cannot be empty",
		}
	}
	//title为空
	if incident.Title == "" {
		return domain.ValidationError{
			Field:   "title",
			Message: "cannot be empty",
		}
	}

	created, err := s.repo.CreateIfAbsent(incident)
	if err != nil {
		return domain.DependencyError{
			Dependency: "incident repository",
			Err:        err,
		}
	}
	if !created {
		return fmt.Errorf(
			"incident %s already exists: %w",
			incident.ID,
			domain.ErrConflict,
		)
	}

	return nil
}
