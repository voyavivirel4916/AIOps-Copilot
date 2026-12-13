package executor

import (
	"context"
	"errors"
	"sync"
)

var (
	ErrQueueFull       = errors.New("executor queue is full")
	ErrExecutorStopped = errors.New("executor has stopped")
)
//定义job
type DiagnosisJob struct {
	ID  string
	Run func(context.Context) (string, error)//Job最核心的：如何运行！
	//context做参数，内部方便响应取消！
	OnComplete func(result string, err error)//成功执行后写最后结果
}

type queuedJob struct {
	ctx context.Context//跟当前排队这一项任务绑定，属于任务生命周期，不是长生命周期
	job DiagnosisJob
}

//executor骨架
type DiagnosisExecutor struct {
	jobs chan queuedJob
	wg sync.WaitGroup//调用stop（）后等一群goroutine全部结束退出才返回
	mu sync.Mutex//互斥锁，用来保护多个 goroutine 共享的数据，协调submit和stop
	stopped bool
}

func NewDiagnosisExecutor(
	queueSize int,
	workerCount int,
) *DiagnosisExecutor {

	e := &DiagnosisExecutor{
		jobs: make(chan queuedJob, queueSize),
	}

	e.wg.Add(workerCount)
	//启动worker，goroutine分别从e.jobs读取任务
	for i := 0; i < workerCount; i++ {
		go e.worker()
	}

	return e
}

func (e *DiagnosisExecutor) worker() {
	defer e.wg.Done()

	for item := range e.jobs {
		if item.ctx.Err() != nil {
			continue
		}

		result, err := RunTask(item.job.ID, "channel.run", func() (string, error) {
			return item.job.Run(item.ctx)
		})

		if item.ctx.Err() != nil {
			continue
		}

		if item.job.OnComplete != nil {
			func() {
				defer RecoverHandler(item.job.ID, "channel.complete")
				item.job.OnComplete(result, err)
			}()
		}
	}
}

func (e *DiagnosisExecutor) Submit(
	ctx context.Context,
	job DiagnosisJob,
) error {

	e.mu.Lock() // 获取互斥锁，避免 Submit 和 Stop 同时读写 stopped/jobs。
	defer e.mu.Unlock() // Submit 返回时自动解锁，确保所有返回路径都会释放锁。

	if e.stopped {
		return ErrExecutorStopped
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	select {
	case e.jobs <- queuedJob{
		ctx: ctx,
		job: job,
	}:
		return nil

	default:
		return ErrQueueFull
	}
}

func (e *DiagnosisExecutor) Stop() {
	e.mu.Lock()

	if e.stopped {
		e.mu.Unlock()
		return
	}

	e.stopped = true
	close(e.jobs)//close不会把queue里已有的job删除，属于“优雅停止”

	e.mu.Unlock()

	e.wg.Wait()//等待进程全部结束，然后返回
}
