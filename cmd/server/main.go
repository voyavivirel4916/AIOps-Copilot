package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/diagnostic"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/queue"
	"log/slog"
	"net"
	stdhttp "net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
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
	listener, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		slog.Error("http listener failed", "error", err)
		os.Exit(1)
	}
	defer listener.Close()
	backend := os.Getenv("QUEUE_BACKEND")
	reliable := backend == "redis"
	if (backend != "" && backend != "channel" && !reliable) || (reliable && cfg.Storage != "mysql") {
		slog.Error("QUEUE_BACKEND must be channel or redis; redis requires STORAGE=mysql")
		os.Exit(1)
	}
	var dbForQueue *sql.DB
	var analyzer diagnostic.Analyzer
	switch cfg.DiagnosisProvider {
	case "simulated":
	case "benchmark":
		delay, err := time.ParseDuration(os.Getenv("SIMULATED_DELAY"))
		if err != nil || delay < 0 {
			slog.Error("invalid SIMULATED_DELAY")
			os.Exit(1)
		}
		analyzer = simulatedAnalyzer{delay}
	case "deepseek":
		client, err := diagnostic.NewDeepSeek(cfg.DeepSeekAPIKey)
		if err != nil {
			slog.Error("model configuration failed", "error", err)
			os.Exit(1)
		}
		analyzer = client
	default:
		slog.Error("unsupported diagnosis provider", "provider", cfg.DiagnosisProvider)
		os.Exit(1)
	}
	slog.Info("diagnosis provider selected", "provider", cfg.DiagnosisProvider)

	// 由 main 组装 repository、service 和 HTTP 路由器之间的依赖。
	var incidentRepository domain.IncidentRepository
	var diagnosisRepository domain.DiagnosisRepository
	switch cfg.Storage {
	case "memory":
		incidentRepository = repository.NewMemoryIncidentRepository()
		diagnosisRepository = repository.NewMemoryDiagnosisRepository()
	case "mysql":
		mysqlConfig := mysql.NewConfig()
		mysqlConfig.User, mysqlConfig.Passwd = cfg.MySQLUser, cfg.MySQLPassword
		mysqlConfig.Net, mysqlConfig.Addr = "tcp", cfg.MySQLAddr
		mysqlConfig.DBName = cfg.MySQLDatabase
		mysqlConfig.Timeout = 5 * time.Second
		mysqlConfig.ReadTimeout = 5 * time.Second
		mysqlConfig.WriteTimeout = 5 * time.Second
		mysqlConfig.Params = map[string]string{"time_zone": "'+00:00'"}
		db, err := sql.Open("mysql", mysqlConfig.FormatDSN())
		if err != nil {
			slog.Error("database initialization failed")
			os.Exit(1)
		}
		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(3 * time.Minute)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = db.PingContext(ctx)
		cancel()
		if err != nil {
			db.Close()
			slog.Error("database connection failed", "error", err)
			os.Exit(1)
		}
		defer db.Close()
		columns, err := db.Query("SELECT log_text FROM diagnoses LIMIT 0")
		if err != nil {
			slog.Error("database schema is outdated; apply migrations/002_diagnosis_log.up.sql", "error", err)
			os.Exit(1)
		}
		columns.Close()
		incidentRepository = repository.NewMySQLIncidentRepository(db)
		mysqlDiagnoses := repository.NewMySQLDiagnosisRepository(db)
		// Single-instance startup: previous pending/running jobs have lost their executor.
		dbForQueue = db
		if !reliable {
			recoveryCtx, recoveryCancel := context.WithTimeout(context.Background(), 5*time.Second)
			recovered, err := mysqlDiagnoses.FailInterrupted(recoveryCtx)
			recoveryCancel()
			if err != nil {
				db.Close()
				slog.Error("interrupted diagnosis recovery failed", "error", err)
				os.Exit(1)
			}
			slog.Info("interrupted diagnoses marked failed", "count", recovered)
		}
		diagnosisRepository = mysqlDiagnoses
	default:
		slog.Error("unsupported storage", "storage", cfg.Storage)
		os.Exit(1)
	}
	slog.Info("storage ready", "storage", cfg.Storage)
	incidentService := service.NewIncidentService(incidentRepository)
	workers := positiveEnv("DIAGNOSIS_WORKERS", 2)
	var diagnosisService *service.DiagnosisService
	var stopWorkers func()
	if reliable {
		rows, err := dbForQueue.Query("SELECT diagnosis_id FROM diagnosis_outbox LIMIT 0")
		if err != nil {
			slog.Error("apply migration 003", "error", err)
			os.Exit(1)
		}
		rows.Close()
		addr := os.Getenv("REDIS_ADDR")
		if addr == "" {
			addr = "127.0.0.1:6379"
		}
		key := os.Getenv("REDIS_STREAM")
		if key == "" {
			key = "aiops:diagnoses"
		}
		client := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("REDIS_PASSWORD"), ContextTimeoutEnabled: true})
		defer client.Close()
		store := queue.Store{DB: dbForQueue, Capacity: positiveEnv("DIAGNOSIS_CAPACITY", 1000)}
		diagnosisService = service.NewReliableDiagnosisService(incidentRepository, diagnosisRepository, analyzer, store.Accept)
		stream := queue.Stream{Store: store, Client: client, Key: key, Consumer: rand.Text(), Analyze: diagnosisService.Analyze}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); stream.Run(ctx, workers) }()
		stopWorkers = func() { cancel(); <-done }
	} else {
		pool := executor.NewDiagnosisExecutor(positiveEnv("DIAGNOSIS_CHANNEL_SIZE", 10), workers)
		diagnosisService = service.NewDiagnosisServiceWithAnalyzer(incidentRepository, diagnosisRepository, pool, analyzer)
		stopWorkers = pool.Stop
	}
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
		serverErr <- server.Serve(listener)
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
		stopWorkers()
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

func positiveEnv(name string, fallback int) int {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		slog.Error("configuration requires a positive integer", "name", name)
		os.Exit(1)
	}
	return n
}

type simulatedAnalyzer struct{ delay time.Duration }

func (a simulatedAnalyzer) Analyze(ctx context.Context, logs string) (diagnostic.Report, error) {
	timer := time.NewTimer(a.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return diagnostic.Report{}, ctx.Err()
	case <-timer.C:
		return diagnostic.Report{Summary: "simulated", PossibleCauses: []string{}, Evidence: []string{strings.TrimSpace(logs)}, NextChecks: []string{"simulated"}}, nil
	}
}
