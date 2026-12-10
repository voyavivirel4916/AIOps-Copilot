# AIOps-Copilot

AIOps-Copilot 是一个使用 Go 构建的 AI 运维助手后端项目。

当前已实现事件管理、MySQL 持久化、后台队列和 DeepSeek 日志分析。完整本机启动、架构与三分钟演示见 [演示指南](docs/demo.md)。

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
- 基于内存 Map 和 MySQL 的 Repository 实现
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
- 多实例任务协调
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
- 默认 STORAGE=memory，重启会丢失记录；STORAGE=mysql 保存记录。完整模型演示使用 MySQL，见演示指南。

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

## 基础模拟演示

在项目根目录打开第一个 PowerShell 终端，设置 `PORT` 并启动服务：

```powershell
$env:PORT = "8081"
$env:STORAGE = "memory"
$env:DIAGNOSIS_PROVIDER = "simulated"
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
## 单实例中断任务恢复

STORAGE=mysql 启动时，数据库连接检查成功后，程序会把库内 pending/running 诊断标为 failed，再启动 Worker 和 HTTP。completed 的状态和结果保留，已 failed 的记录保留。日志 interrupted diagnoses marked failed 的 count 表示本次更新数量。恢复失败会使启动失败。

该规则适用于一个数据库由一个服务实例执行任务的部署。启动前需确保此前实例已退出；多个实例共享库需要额外的任务归属或租约机制。此处没有自动重试任务，重新诊断需使用新诊断 ID。种子中的 pending 记录也符合恢复条件，下一次启动可能变成 failed。

TestMySQLCrashRecovery 使用独立随机测试库和测试子进程。子进程让一个 Job 阻塞在 running，另一个经 Service 提交进入 pending，然后以退出码 23 立即结束。父测试确认遗留状态，再调用与启动流程相同的恢复方法，检查 failed、完成结果保留及重复恢复零更新。该测试验证 Service/Executor/Repository 路径，HTTP 入口沿用已有测试。

本机设置 AIOPS_TEST_MYSQL_PASSWORD 后运行：
go test ./internal/repository -run '^TestMySQLCrashRecovery$' -v -count=1

## Day 4 日志诊断

在 mysql 客户端选择应用库后，执行一次增量迁移：
USE aiops_copilot;
source D:/Code/Go/AIOps-Copilot/migrations/002_diagnosis_log.up.sql

新建库按 001_core.up.sql、002_diagnosis_log.up.sql、seed.sql 的顺序初始化。测试会在独立随机库自动执行这些步骤。002 down 会删除日志列及其内容，仅用于明确回退。

启动时设置 STORAGE=mysql、DIAGNOSIS_PROVIDER=deepseek、MYSQL_PASSWORD 和 DEEPSEEK_API_KEY。环境变量在启动 Go 的窗口设置；.env.example 仅作示例，不会自动加载。模型为 DeepSeek 官方 deepseek-flash，非思考模式。请求包含 id、incident_id、log_text（非空且最多 32768 字节）。HTTP 请求体上限 64 KiB。

POST 先保存 pending 及输入日志，再进入 Worker。模型分析有 45 秒超时，要求 summary、possible_causes、evidence、next_checks；引用必须是输入日志中的非空原文。合法报告保存为 completed，信息不足也可以是合法结论；模型请求失败、截断、字段缺失、引用无效或超时会使任务 failed。GET 保留 result 字符串，并添加 report 对象用于读取结构化报告。引用包含检查只能确认原文存在，不能证明推理正确，仍需人工评测。

模拟模式是默认值。模拟模式接受原来的无日志请求，提交日志会明确报错。DeepSeek 模式要求 log_text。旧记录可继续 GET，旧的纯文本 result 对应 report=null。

在 PowerShell 运行：
powershell -NoProfile -ExecutionPolicy Bypass -File examples/day4_demo.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File examples/day4_demo.ps1 -Insufficient

脚本分别提交超时日志和信息不足日志，使用新 ID，轮询到终态并显示 report。运行前 MySQL 中需有种子服务 svc-001。

启动演示服务可运行：
powershell -NoProfile -ExecutionPolicy Bypass -File examples/start_deepseek.ps1

脚本使用本机 root、127.0.0.1:3306、aiops_copilot 与 8081，按需提示密码和 Key，结束时清除子 PowerShell 的凭据环境变量。先应用 002 迁移并停止同库旧实例。

## 可靠任务队列和性能复现

- [入门理解版](docs/engineering/queue-intro.md)
- [面试深入版](docs/engineering/queue-interview.md)
- [运行与压测复现](docs/engineering/queue-reproduce.md)
- [实施与实测记录](docs/engineering/queue-results.md)
