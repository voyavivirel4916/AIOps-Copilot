package diagnostic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeepSeekAnalyze(t *testing.T) {
	logs := "service=order-api connect mysql: i/o timeout"
	cases := []struct {
		name      string
		content   string
		finish    string
		status    int
		wantError bool
	}{
		{"valid", `{"summary":"连接超时","possible_causes":["网络不可达"],"evidence":["i/o timeout"],"next_checks":["检查端口"]}`, "stop", 200, false},
		{"insufficient", `{"summary":"信息不足","possible_causes":[],"evidence":["service=order-api"],"next_checks":["补充错误上下文"]}`, "stop", 200, false},
		{"invented evidence", `{"summary":"连接超时","possible_causes":[],"evidence":["server crashed"],"next_checks":["检查端口"]}`, "stop", 200, true},
		{"missing fields", `{"summary":"连接超时"}`, "stop", 200, true},
		{"invalid JSON", "plain text", "stop", 200, true},
		{"truncated", "{}", "length", 200, true},
		{"rate limited", "", "", 429, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("missing bearer key")
				}
				var payload struct {
					Model    string `json:"model"`
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Model != "deepseek-flash" || len(payload.Messages) != 2 {
					t.Error("invalid request")
				} else if payload.Messages[1].Content != logs {
					t.Error("log input changed")
				}
				w.WriteHeader(tc.status)
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{
					map[string]any{"finish_reason": tc.finish, "message": map[string]string{"content": tc.content}},
				}})
			}))
			defer server.Close()
			client, err := NewDeepSeek("test-key")
			if err != nil {
				t.Fatal(err)
			}
			client.endpoint = server.URL
			report, err := client.Analyze(context.Background(), logs)
			if (err != nil) != tc.wantError {
				t.Fatalf("report=%+v err=%v", report, err)
			}
			if !tc.wantError && report.Summary == "" {
				t.Fatal("missing summary")
			}
		})
	}
}

func TestDeepSeekTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
		}
	}))
	defer server.Close()
	client, err := NewDeepSeek("test-key")
	if err != nil {
		t.Fatal(err)
	}
	client.endpoint = server.URL
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = client.Analyze(ctx, "log line")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", err)
	}
}
