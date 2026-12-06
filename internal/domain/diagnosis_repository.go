package domain

type DiagnosisRepository interface {
	CreateIfAbsent(diagnosis Diagnosis) (bool, error)
	Save(diagnosis Diagnosis) error
	FindByID(id string) (Diagnosis, bool, error)
}
