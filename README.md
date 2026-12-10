# AIOps-Copilot

AIOps-Copilot 是一个使用 Go 构建的 AI 运维助手后端项目。

## 项目要解决的问题

在实际的软件系统中，开发和运维人员往往需要从多个来源查看服务状态、日志、警告和故障信息。

AIOps-Copilot 把事件记录和日志诊断放在同一个后端服务里。比如服务出现数据库连接超时，开发或运维人员可以先记录事件，再提交相关日志，稍后查看可能原因、原文证据和建议检查项。

目前主要提供：

- 健康检查和事件创建，通过 HTTP 接口提交诊断、查询进度与结果。
- 内存和 MySQL 两种存储方式。默认可以在本地直接运行。
- Channel 和 Redis Streams 两种后台队列。诊断默认使用模拟结果，也可以接入 DeepSeek 分析日志。

## 技术栈与架构

服务用 Go 和 Gin 提供 HTTP 接口，MySQL 保存事件和诊断，Redis Streams 用于可选的持久化任务分发。HTTP 层处理请求和响应，Service 负责业务流程，领域模型约束状态转换，Repository 封装数据访问。

```mermaid
flowchart LR
    API[HTTP 接口] --> S[Service]
    S -->|Channel 模式| C[有界 Channel]
    C --> W[本地 Worker Pool]
    S -->|Redis 模式| O[MySQL 任务与 Outbox]
    O --> D[后台投递]
    D --> R[Redis Streams]
    R --> G[消费者组]
    W --> A[分析日志并保存结果]
    G --> A
```

默认的 Channel 模式适合本地或单实例运行。固定数量的 Worker 从有界队列取任务，缓冲区满时返回 HTTP 503。进程退出会丢失内存中的任务队列。使用 MySQL 时，Channel 模式会在重启时把中断任务标记为失败。

Redis 模式把任务和待发送记录写入同一个 MySQL 事务，这就是 Transactional Outbox。后台投递器可以补发尚未完成的任务。消费者组在实例之间分配消息，每个实例仍限制并发，MySQL 同时限制任务积压。消费者拿到执行租约后才开始分析，失败后可以按计划重试，处理结果提交后再确认消息。消息可能重复投递，同一个任务库应统一使用一种队列模式。实现细节见 [可靠队列说明](docs/engineering/queue-interview.md)。

## 项目结构

```text
cmd/server/            服务入口与依赖组装
internal/http/         路由和请求处理
internal/service/      事件与诊断流程
internal/domain/       领域模型与状态约束
internal/repository/   内存与 MySQL 存储
internal/executor/     Channel Worker Pool
internal/queue/        Redis 消费与 MySQL Outbox
internal/diagnostic/   日志分析
migrations/            数据库脚本
examples/              请求示例与压测脚本
docs/                  工程文档
```

## 快速启动

需要 Go 1.27.1。从仓库根目录启动，默认使用内存、Channel 和模拟诊断。

```powershell
go run ./cmd/server
```

在另一个终端创建事件，提交诊断，再通过返回的 ID 查询结果。

```powershell
$url = 'http://localhost:8080'
Invoke-RestMethod "$url/health"
Invoke-RestMethod "$url/incidents" -Method Post -ContentType application/json -InFile examples/create_incident.json
$body = @{ id = "diag-$([guid]::NewGuid())"; incident_id = 'inc-002' } | ConvertTo-Json
$job = Invoke-RestMethod "$url/diagnoses" -Method Post -ContentType application/json -Body $body
Invoke-RestMethod "$url/diagnoses/$($job.id)"
```

如果需要 Redis 模式，先准备 MySQL 和 Redis。在仓库根目录打开 MySQL 客户端，依次执行：

```sql
SOURCE migrations/001_core.up.sql
USE aiops_copilot;
SOURCE migrations/002_diagnosis_log.up.sql
SOURCE migrations/003_reliable_queue.up.sql
SOURCE migrations/seed.sql
```

```powershell
$env:STORAGE = 'mysql'
$env:QUEUE_BACKEND = 'redis'
$env:MYSQL_PASSWORD = Read-Host '本地 MySQL 密码'
go run ./cmd/server
```

种子数据已包含事件 `inc-002`，可以跳过创建事件，直接提交诊断。其他连接参数见 [.env.example](.env.example)。DeepSeek 的配置和日志示例见 [演示指南](docs/demo.md)。

## 性能对照

本机短突发测试使用 MySQL 8.4、Redis 7.4、两个 Worker 和固定 10 ms 的模拟分析。每轮提交 100 个请求，最多 16 并发，每组重复三轮。数据采集于 Lua 清理改动前。

| 配置 | 每轮完成数 | 完成/秒 | 终态观测 p95 |
| --- | ---: | ---: | ---: |
| Channel，容量 12 | 30–31 | 40.2–52.0 | 467–612 ms |
| Redis，同容量 12 | 39–40 | 26.6–29.4 | 1,092–1,214 ms |
| Redis，原生容量 1000 | 100 | 29.6–34.3 | 1,635–1,871 ms |

同容量下，Channel 的完成速率更高。Redis 使用原生容量时接下了全部请求，等待时间也更长。完成速率包含排空时间，终态延迟包含查询等待。[完整实验记录](docs/engineering/queue-results.md)

## 测试与文档

```powershell
go test ./...
go vet ./...
```

- [本地演示与 DeepSeek 配置](docs/demo.md)
- [双队列流程](docs/engineering/queue-intro.md) · [可靠队列实现细节](docs/engineering/queue-interview.md)
- [集成测试与压测复现](docs/engineering/queue-reproduce.md) · [实验数据和验证范围](docs/engineering/queue-results.md)
