package executor

import (
	"errors"
	"log/slog"
	"reflect"
	"runtime/debug"
)

// RunTask converts a panic in one synchronous job into the normal error path.
func RunTask(id, stage string, run func() (string, error)) (result string, err error) {
	defer func() {
		if value := recover(); value != nil {
			LogPanic(id, stage, value)
			err = errors.New("diagnosis task panicked")
		}
	}()
	return run()
}

// RecoverHandler protects the worker if completion or persistence itself panics.
// There is no safe second callback or ACK in that case.
func RecoverHandler(id, stage string) {
	if value := recover(); value != nil {
		LogPanic(id, stage, value)
	}
}

// LogPanic records only the kind: even type names can contain struct tags.
func LogPanic(id, stage string, value any) {
	slog.Error("diagnosis panic", "diagnosis_id", id, "stage", stage,
		"panic_kind", reflect.ValueOf(value).Kind().String(), "stack", string(debug.Stack()))
}
