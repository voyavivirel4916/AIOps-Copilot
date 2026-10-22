package domain

import "errors"

var (
	//资源不存在
	ErrNotFound = errors.New("not found")
	//资源或状态冲突
	ErrConflict = errors.New("conflict")
)
//用户输入/业务参数不合法
type ValidationError struct {
	Field   string
	Message string
}

func (e ValidationError) Error() string {
	return e.Field + ": " + e.Message
}
//数据库、redis、外部api等依赖失败
type DependencyError struct {
	Dependency string
	Err        error
}

func (e DependencyError) Error() string {
	return "dependency " + e.Dependency + " failed"
}

func (e DependencyError) Unwrap() error {
	return e.Err
}

