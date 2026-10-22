package domain

// 对incident进行诊断
import "errors"

//定义一种新类型专门表示诊断状态
type DiagnosisStatus string

//给状态定义合法值
const (
	DiagnosisPending   DiagnosisStatus = "pending"
	DiagnosisRunning   DiagnosisStatus = "running"
	DiagnosisCompleted DiagnosisStatus = "completed"
	DiagnosisFailed    DiagnosisStatus = "failed"
)

//定义diagnosis类型
type Diagnosis struct {
	ID         string
	IncidentID string
	status     DiagnosisStatus //status特意用小写不会被外部修改
	Result     string
}

//定义构造函数，依旧状态不随意更改
//加error，不是只让状态转换合法，还要保证领域对象创建出来的时候本身就是合法的
func NewDiagnosis(id, incidentID string) (Diagnosis, error) {
	if id == "" {
		return Diagnosis{}, errors.New("diagnosis id cannot be empty")
	}

	if incidentID == "" {
		return Diagnosis{}, errors.New("incident id cannot be empty")
	}

	return Diagnosis{
		ID:         id,
		IncidentID: incidentID,
		status:     DiagnosisPending,
	}, nil
}

func (d Diagnosis) Status() DiagnosisStatus {
	return d.status
}

func (d *Diagnosis) Start() bool {
	if d.status != DiagnosisPending {
		return false
	}

	d.status = DiagnosisRunning
	return true
}

func (d *Diagnosis) Complete(result string) bool {
	if d.status != DiagnosisRunning {
		return false
	}

	if result == "" {
		return false
	}

	d.Result = result
	d.status = DiagnosisCompleted
	return true
}

func (d *Diagnosis) Fail() bool {
	if d.status != DiagnosisPending && d.status != DiagnosisRunning {
		return false
	}

	d.status = DiagnosisFailed
	return true
}
