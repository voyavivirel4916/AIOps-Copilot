package executor

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

type privateValue struct{ text string }

func (v privateValue) String() string { return v.text }

func TestPanicLogRedaction(t *testing.T) {
	var output bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	for _, value := range []any{
		"secret-input", errors.New("secret-input"), privateValue{"secret-input"},
		struct {
			Token string `json:"secret-input"`
		}{},
	} {
		output.Reset()
		_, err := RunTask("test-id", "channel.run", func() (string, error) { panic(value) })
		if err == nil || strings.Contains(err.Error(), "secret-input") || strings.Contains(err.Error(), "goroutine") {
			t.Fatal("expected sanitized error")
		}
		log := output.String()
		if strings.Contains(log, "secret-input") || !strings.Contains(log, "test-id") ||
			!strings.Contains(log, "channel.run") || !strings.Contains(log, "runtime/debug.Stack") {
			t.Fatal("panic log leaked content or omitted context")
		}
	}
}
