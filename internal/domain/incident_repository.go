package domain

type IncidentRepository interface {
	CreateIfAbsent(incident Incident) (bool, error)
	Save(incident Incident) error
	FindByID(id string) (Incident, bool, error)
}
