package executor

import (
	"context"
	"errors"
	"testing"
	"time"
)

//正常执行job
func TestDiagnosisExecutorRunsJob(t *testing.T) {
	e := NewDiagnosisExecutor(2, 1)
	defer e.Stop()

	type completion struct {
		result string
		err    error
	}

	completed := make(chan completion, 1)

	job := DiagnosisJob{
		ID: "diag-001",

		Run: func(ctx context.Context) (string, error) {
			return "database timeout", nil
		},

		OnComplete: func(result string, err error) {
			completed <- completion{
				result: result,
				err:    err,
			}
		},
	}

	err := e.Submit(context.Background(), job)
	if err != nil {
		t.Fatalf("unexpected submit error: %v", err)
	}

	select {
	case got := <-completed:
		if got.err != nil {
			t.Fatalf("unexpected job error: %v", got.err)
		}

		if got.result != "database timeout" {
			t.Errorf(
				"expected database timeout, got %s",
				got.result,
			)
		}
		//等一会儿再检查，超过就默认程序卡住然后报错
		//用 channel 做同步，用 timeout 做保险
	case <-time.After(time.Second):
		t.Fatal("job did not complete in time")
	}
}

//context取消后，不允许写最终结果
func TestDiagnosisExecutorCancelDoesNotComplete(t *testing.T) {
	e := NewDiagnosisExecutor(1, 1)

	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{})
	completed := make(chan struct{}, 1)

	job := DiagnosisJob{
		ID: "diag-001",

		Run: func(ctx context.Context) (string, error) {
			close(started)

			<-ctx.Done()

			return "should not be saved", ctx.Err()
		},

		OnComplete: func(result string, err error) {
			completed <- struct{}{}
		},
	}

	err := e.Submit(ctx, job)
	if err != nil {
		t.Fatalf("unexpected submit error: %v", err)
	}

	// 确认 Job 已经真正开始执行
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("job did not start")
	}

	// 用户取消任务
	cancel()

	// Stop 会等待 Worker 正常退出
	e.Stop()

	// 被取消的任务不应该进入 OnComplete
	select {
	case <-completed:
		t.Fatal("cancelled job should not complete")

	default:
	}
}

//timeout通知
func TestDiagnosisExecutorTimeout(t *testing.T) {
	e := NewDiagnosisExecutor(1, 1)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		50*time.Millisecond,
	)
	defer cancel()

	runErr := make(chan error, 1)
	completed := make(chan struct{}, 1)

	job := DiagnosisJob{
		ID: "diag-001",

		Run: func(ctx context.Context) (string, error) {
			<-ctx.Done()

			err := ctx.Err()
			runErr <- err

			return "", err
		},

		OnComplete: func(result string, err error) {
			completed <- struct{}{}
		},
	}

	err := e.Submit(ctx, job)
	if err != nil {
		t.Fatalf("unexpected submit error: %v", err)
	}

	e.Stop()

	err = <-runErr

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf(
			"expected DeadlineExceeded, got %v",
			err,
		)
	}

	select {
	case <-completed:
		t.Fatal("timed out job should not complete")

	default:
	}
}

//queue full
func TestDiagnosisExecutorQueueFull(t *testing.T) {
	// Queue 容量 1，Worker 数量 1
	e := NewDiagnosisExecutor(1, 1)

	started := make(chan struct{})
	release := make(chan struct{})

	firstJob := DiagnosisJob{
		ID: "diag-001",

		Run: func(ctx context.Context) (string, error) {
			close(started)

			// 故意占住唯一的 Worker
			<-release

			return "done", nil
		},
	}

	err := e.Submit(context.Background(), firstJob)
	if err != nil {
		t.Fatalf("unexpected submit error: %v", err)
	}

	// 确保 Worker 已经拿走第一个 Job
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first job did not start")
	}

	secondJob := DiagnosisJob{
		ID: "diag-002",

		Run: func(ctx context.Context) (string, error) {
			return "done", nil
		},
	}

	// Worker 正忙，所以第二个 Job 会留在 Queue 中
	err = e.Submit(context.Background(), secondJob)
	if err != nil {
		t.Fatalf("unexpected second submit error: %v", err)
	}

	thirdJob := DiagnosisJob{
		ID: "diag-003",

		Run: func(ctx context.Context) (string, error) {
			return "done", nil
		},
	}

	// Worker 忙 + Queue 已满
	err = e.Submit(context.Background(), thirdJob)

	if !errors.Is(err, ErrQueueFull) {
		t.Fatalf(
			"expected ErrQueueFull, got %v",
			err,
		)
	}

	// 让第一个任务结束，否则 Stop 会一直等它
	close(release)

	e.Stop()
}

//stop后不能再submit
func TestDiagnosisExecutorRejectsSubmitAfterStop(t *testing.T) {
	e := NewDiagnosisExecutor(1, 1)

	e.Stop()

	job := DiagnosisJob{
		ID: "diag-001",

		Run: func(ctx context.Context) (string, error) {
			return "done", nil
		},
	}

	err := e.Submit(context.Background(), job)

	if !errors.Is(err, ErrExecutorStopped) {
		t.Fatalf(
			"expected ErrExecutorStopped, got %v",
			err,
		)
	}
}

//固定woker生效
func TestDiagnosisExecutorLimitsConcurrentWorkers(t *testing.T) {
	e := NewDiagnosisExecutor(3, 2)

	started := make(chan string, 3)
	release := make(chan struct{})

	makeJob := func(id string) DiagnosisJob {
		return DiagnosisJob{
			ID: id,

			Run: func(ctx context.Context) (string, error) {
				started <- id

				<-release

				return "done", nil
			},
		}
	}

	for _, id := range []string{
		"diag-001",
		"diag-002",
		"diag-003",
	} {
		err := e.Submit(
			context.Background(),
			makeJob(id),
		)

		if err != nil {
			t.Fatalf(
				"unexpected submit error: %v",
				err,
			)
		}
	}

	// 两个 Worker 都应该各拿到一个任务
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("expected two jobs to start")
		}
	}

	// 第三个任务绝对不应该已经开始，
	// 因为两个 Worker 都被 release 卡住了
	select {
	case id := <-started:
		t.Fatalf(
			"job %s started even though all workers were busy",
			id,
		)

	default:
	}

	// 释放两个 Worker
	close(release)

	e.Stop()
}