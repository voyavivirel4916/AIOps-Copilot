# AIOps-Copilot

AIOps-Copilot 是一个使用 Go 构建的 AI 运维助手后端项目。

项目从一个最小可运行、可测试的 HTTP 服务开始，后续逐步加入事件管理、数据持久化、日志分析以及 AI 辅助诊断等能力。

## 项目要解决的问题

在实际的软件系统中，开发和运维人员往往需要从多个来源查看服务状态、日志、警告和故障信息。

AIOps-Copilot 希望提供一个统一的后端服务，首先完成基础的服务状态检查和事件管理能力，并在后续版本中逐步加入 AI 辅助分析功能，帮助用户理解和处理系统运行过程中出现的问题。

## 目标用户

- 后端开发人员
- DevOps / SRE 工程师
- 需要轻量级运维辅助工具的小型开发团队

## V1 范围

第一版主要目标不是实现完整的 AI 运维平台，而是建立一个小型、可运行、可测试、可继续扩展的 Go 后端服务。

当前 V1 包括：

- 可运行的 Go HTTP 服务
- 从环境变量读取基础配置
- `GET /health` 健康检查接口
- JSON HTTP 响应
- `Service`、`Incident`、`Diagnosis` 领域模型
- 受约束的 Diagnosis 状态转换
- `IncidentRepository` 接口
- 基于内存 Map 的 Repository 实现
- Incident Service 业务层
- 手工依赖注入
- Validation、NotFound、Conflict、Dependency 错误分类
- Go error wrapping 与错误链
- 领域错误到 HTTP 状态码的统一映射
- HTTP Handler、Domain、Repository、Service 自动化测试
- Fake Repository 测试
- 表驱动测试覆盖正常路径及主要失败路径
- Diagnosis 异步任务执行器
- 有界任务队列（bounded job queue）
- 固定数量 Worker 的并发执行模型
- 基于 Context 的任务取消与超时
- 队列满时快速失败，避免永久阻塞
- Executor 优雅停止并等待 Worker 退出
- 并发、取消、超时、队列满等自动化测试
- 使用 Go Race Detector 检查数据竞争

## V1 暂不实现

以下功能暂时不属于 V1 的范围：

- 微服务架构
- Kubernetes 部署
- 用户认证与权限管理
- 数据库集成
- 日志采集系统
- 复杂监控仪表盘
- 多 Agent 工作流
- 完整的生产级 AI 故障诊断

这些功能可能在后续版本中逐步加入。

## 项目结构

```text
AIOps-Copilot/
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── config/
│   │   └── config.go
│   ├── domain/
│   │   ├── errors.go
│   │   ├── service.go
│   │   ├── incident.go
│   │   ├── incident_repository.go
│   │   ├── diagnosis.go
│   │   └── diagnosis_test.go
│   ├── executor/
│   │   ├── diagnosis_executor.go
│   │   ├── diagnosis_executor_test.go
│   │   └── race_demo_test.go
│   ├── http/
│   │   ├── errors.go
│   │   ├── errors_test.go
│   │   ├── health.go
│   │   └── health_test.go
│   ├── repository/
│   │   ├── memory_incident_repository.go
│   │   └── memory_incident_repository_test.go
│   └── service/
│       ├── incident_service.go
│       └── incident_service_test.go
├── go.mod
├── .gitignore
└── README.md
```

## 当前架构

当前项目采用简单的分层结构：

```text
HTTP Handler
    ↓
Service
    ↓
Repository Interface
    ↑
Repository Implementation

耗时诊断任务
    ↓
Diagnosis Executor
    ↓
Bounded Job Queue
    ↓
Fixed Worker Pool
    ↓
Job.Run(ctx)
```

## 并发模型

当前诊断任务执行流程：

```text
Submit(Job)
    ↓
Bounded Queue
    ↓
┌───────────────┐
│  Worker Pool  │
│ W1  W2  ...Wn │
└───────────────┘
    ↓
Job.Run(ctx)
```


### goroutine 生命周期图

```text
NewDiagnosisExecutor
        │
        ├── go worker 1 ──┐
        ├── go worker 2 ──┤
        └── go worker N ──┤
                          │
Submit → jobs channel → worker
                          │
                  检查 ctx.Err()
                          │
                ┌─────────┴─────────┐
                │                   │
             未取消             取消 / 超时
                │                   │
           Job.Run(ctx)           跳过任务
                │                   │
         再次检查 ctx.Err()          │
                │                   │
       ┌────────┴────────┐          │
       │                 │          │
   未取消 / 超时      取消 / 超时     │
       │                 │          │
 OnComplete（如有）    丢弃结果       │
       │                 │          │
       └────────┬────────┴──────────┘
                ↓
          等待下一个 Job

Stop()
  ↓
标记 stopped，拒绝新任务
  ↓
close(jobs)
  ↓
worker 消费完队列中的剩余任务
  ↓
worker 退出 range
  ↓
wg.Done()
  ↓
wg.Wait() 返回
  ↓
Executor 停止
```

## 运行前提

- 本项目当前在 Windows PowerShell、Go 1.27.1 下验证。
- 在项目根目录执行命令。
- 首次运行可能需要联网下载 Go 模块依赖。
- 演示使用 8081 端口；启动前应确认该端口未被其他进程占用。
- 数据存储在内存中，重启服务后需要重新创建 Incident 和 Diagnosis。

## 自动化检查

在项目根目录执行普通测试：

```powershell
go test ./...
```

Windows 下运行 race 检测需要可用的 C 编译器。
以下示例使用安装在默认位置的 MSYS2 UCRT64 GCC；
如果安装位置不同，需要调整路径：

```powershell
$env:CGO_ENABLED = "1"
$env:CC = "C:\msys64\ucrt64\bin\gcc.exe"
$env:PATH = "C:\msys64\ucrt64\bin;$env:PATH"

go test -race ./...
```

执行静态检查：

```powershell
go vet ./...
```

每条检查命令执行后，可立即运行 `$LASTEXITCODE` 查看退出码；
预期为 0。测试中的 `[no test files]` 表示该包没有测试文件。

## 本地演示

在项目根目录打开第一个 PowerShell 终端，设置 `PORT` 并启动服务：

```powershell
$env:PORT = "8081"
go run ./cmd/server
```

保持服务运行；另开一个 PowerShell 终端，在项目根目录执行以下请求：

```powershell
# 健康检查
curl.exe -i http://localhost:8081/health

# 创建 Incident（预期 HTTP 201）
curl.exe -i -X POST http://localhost:8081/incidents `
  -H "Content-Type: application/json" `
  --data-binary "@examples/create_incident.json"

# 创建 Diagnosis（预期 HTTP 202，后台异步执行）
curl.exe -i -X POST http://localhost:8081/diagnoses `
  -H "Content-Type: application/json" `
  --data-binary "@examples/create_diagnosis.json"

# 查询 Diagnosis；如仍为 pending 或 running，再次执行直到 completed
curl.exe -i http://localhost:8081/diagnoses/diag-001
```

示例 JSON 文件使用同一个 Incident ID（`inc-002`），先创建 Incident 再创建 Diagnosis。服务使用内存 Repository，停止并重新启动服务后，已创建的 Incident 和 Diagnosis 都会清空。

## 环境变量配置

配置项与默认值见 `.env.example`。当前程序读取进程环境变量，
不会自动加载 `.env` 文件。

PowerShell 中可通过 `$env:PORT = "8081"` 指定监听端口，
未设置时默认使用 8080。

## 停止服务

在运行服务的终端按一次 Ctrl+C，程序会开始收尾：

1. 停止接收新连接，等待在途 HTTP 请求。
2. 停止接收新的诊断 Job，等待已接收的任务。
3. HTTP 与 Worker 共用约 5 秒的收尾预算。

正常完成时输出 `service stopped`。
收尾失败或超时时输出 `service exiting with errors`，退出码为 1；
此时尚未完成的任务不保证完成或保存结果。

当前程序在开始收尾后恢复 Ctrl+C 的默认行为，
再次按 Ctrl+C 可能立即终止进程。

Windows 下需要直接观察程序退出码时，可以构建后运行：

```powershell
go build -o "$env:TEMP\aiops-day6-server.exe" ./cmd/server
$env:PORT = "8081"
& "$env:TEMP\aiops-day6-server.exe"
```

程序退出后，在同一终端立即执行 `$LASTEXITCODE` 查看退出码。