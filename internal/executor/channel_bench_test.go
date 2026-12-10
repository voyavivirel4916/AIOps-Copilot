package executor

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func BenchmarkChannel(b *testing.B) {
	for _, workload := range []struct {
		name  string
		delay time.Duration
	}{{"zero", 0}, {"10ms", 10 * time.Millisecond}} {
		b.Run(workload.name, func(b *testing.B) {
			pool := NewDiagnosisExecutor(10, 2)
			defer pool.Stop()
			job := DiagnosisJob{Run: func(context.Context) (string, error) { time.Sleep(workload.delay); return "simulated", nil }}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for pool.Submit(context.Background(), job) == ErrQueueFull {
					runtime.Gosched()
				}
			}
			pool.Stop()
		})
	}
}
