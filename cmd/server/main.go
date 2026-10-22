package main

import (
	"context"
	"errors"
	"log/slog"
	stdhttp "net/http"
	"os"
	"os/signal"
	"time"

	"github.com/voyavivirel4916/AIOps-Copilot/internal/config"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
	apphttp "github.com/voyavivirel4916/AIOps-Copilot/internal/http"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/repository"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/service"
)

func main() {
	//创建一个向终端输出 JSON 的日志器，并将它设为默认日志器。
	// os.Stdout 就是程序的标准输出。
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	// 读取服务器配置，例如监听端口。
	cfg := config.Load()

	// 由 main 组装 repository、service 和 HTTP 路由器之间的依赖。
	incidentRepository := repository.NewMemoryIncidentRepository()
	incidentService := service.NewIncidentService(incidentRepository)
	diagnosisRepository := repository.NewMemoryDiagnosisRepository()
	diagnosisExecutor := executor.NewDiagnosisExecutor(10, 2)
	diagnosisService := service.NewDiagnosisService(
		incidentRepository,
		diagnosisRepository,
		diagnosisExecutor,
	)

	// 创建 Gin 路由器，并注入事故与诊断业务所需的 service。
	router := apphttp.NewRouter(incidentService, diagnosisService)

	// 使用 Go 标准库的 HTTP 服务器监听端口；
	// Gin 路由器实现了 HTTP Handler 接口，因此可以作为请求处理器交给它。
	server := &stdhttp.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	// 接收 Ctrl+C 通知。
	signalCtx, stopSignals := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stopSignals()

	// HTTP 启动会一直阻塞，因此放到另一个 goroutine。
	// 出错时，通过这个 channel 通知 main。
	serverErr := make(chan error, 1)

	go func() {
		slog.Info("server starting", "addr", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	failed := false

	// 等待两件事之一：用户要求退出，或 HTTP 服务发生错误。
	select {
	case <-signalCtx.Done():
		slog.Info("shutdown requested")
	case err := <-serverErr:
		if !errors.Is(err, stdhttp.ErrServerClosed) {
			slog.Error("http server failed", "error", err)
			failed = true
		}
	}

	// 恢复 Ctrl+C 默认行为；收尾期间再按一次可以直接退出。
	stopSignals()

	// 从开始收尾算起，HTTP 和 Worker 共用这 5 秒预算。
	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)

	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("http shutdown failed", "error", err)
		failed = true

		// Shutdown 超时不会自动强制关闭活动连接。
		if closeErr := server.Close(); closeErr != nil {
			slog.Error("http close failed", "error", closeErr)
		}
	}

	// Stop 会等待 Worker，所以让它在另一个 goroutine 中执行。
	// main 同时观察“完成通知”和“超时通知”。
	workersDone := make(chan struct{})

	go func() {
		diagnosisExecutor.Stop()
		close(workersDone)
	}()

	select {
	case <-workersDone:
		slog.Info("workers stopped")
	case <-shutdownCtx.Done():
		slog.Error("worker shutdown timed out")
		failed = true
	}

	cancel()

	if failed {
		slog.Error("service exiting with errors")
		os.Exit(1)
	}

	slog.Info("service stopped")
}
