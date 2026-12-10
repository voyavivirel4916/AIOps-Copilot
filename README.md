# AIOps Copilot

一个用于 Go 后端学习和面试展示的异步日志诊断服务。客户端创建事故、提交诊断并按 ID 查询状态和结果。默认返回模拟结果，配置 DeepSeek 后可生成含原文证据的结构化报告。

## 双队列架构

```mermaid
flowchart LR
    API[HTTP /diagnoses] --> S[诊断 Service]
    S -->|Channel 模式| C[有界 Channel]
    C --> W[本地 Worker Pool]
    S -->|Redis 模式| T[MySQL 同事务写任务与 outbox]
    T --> D[Dispatcher]
    D --> R[Redis Stream 消费者组]
    R --> P[固定数量的消费者]
    P --> L[MySQL 条件领取与执行租约]
    L --> A[模拟诊断或 DeepSeek]
    W --> A
    A --> F[保存结果或安排重试]
    F -->|Redis 路径提交成功后| K[Lua 确认并删除]
```

| | Channel | Redis Stream |
| --- | --- | --- |
| 依赖 | 内存或 MySQL | MySQL 与 Redis |
| 并发 | 每实例默认 2 个 Worker，缓冲 10 | 每实例默认 2 个消费者，全库默认 1000 个未终态任务 |
| 过载 | 缓冲满时拒绝 | MySQL 容量行在事务内串行检查积压 |
| 恢复 | MySQL 模式启动时将中断任务标为失败，适用于单实例 | outbox 补投、PEL 回收、消费者组重建与执行租约接管 |

两种模式满载均返回 HTTP 503 和 Retry-After。Redis 模式的 202 表示任务和 outbox 已提交。实例间须使用相同队列配置与同一任务库，同一任务库只能运行一种队列模式。

## 可靠路径

1. **Transactional Outbox**。任务与待发送记录同事务提交。Dispatcher 取得发送租约后执行 XADD，再用 dispatch_version 更新发布时间。失败重试会推进版本，避免迟到的发布确认覆盖下次重试时间。
2. **执行租约**。MySQL 行锁控制领取。固定 60 秒租约配合 45 秒分析超时。终态和重试写入都要求当前 execution_version 和未过期租约。
3. **重试与回收**。最多领取 3 次，前两次分析失败后分别等待 1 秒、2 秒。未确认消息可用 XAUTOCLAIM 回收。消费者遇到 NOGROUP 自动重建组，未终态 outbox 仍可补投。
4. **确认清理**。业务提交后才 ACK。Lua 在当前单组 Stream 内原子执行 XACK；只在返回 1 时 XDEL。重复确认、组不存在或消息未投递时，本次没有确认记录可移除，消息保留。已删除正文但仍在 PEL 的消息可以确认。

通知可能重复投递，外部分析也可能在租约失效后被再次调用。版本校验限制的是结果写入。MySQL 是任务状态和执行权的事实源，Lua 原子性只覆盖 Redis 命令。

## 本地启动

需要 Go 1.27.1。以下命令在仓库根目录以 PowerShell 执行，服务监听 8080。

```powershell
go run ./cmd/server
```

默认使用内存、Channel 和模拟诊断。Redis 路径先准备 MySQL 8.4 和 Redis 7.4，使用 MySQL 客户端依次执行：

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
$env:REDIS_ADDR = '127.0.0.1:6379'
go run ./cmd/server
```

连接地址、用户名、Stream 和容量等配置见 [.env.example](.env.example)。Redis 应使用专用 Stream，建议开启持久化。需要真实模型分析时设置 DIAGNOSIS_PROVIDER=deepseek 和 DEEPSEEK_API_KEY，提交时提供 log_text。

在另一个终端用种子事故发起诊断。内存模式需要先 [创建事故](examples/create_incident.json)。

```powershell
$body = @{ id = "demo-$([guid]::NewGuid())"; incident_id = 'inc-002' } | ConvertTo-Json
$job = Invoke-RestMethod http://localhost:8080/diagnoses -Method Post -ContentType application/json -Body $body
Invoke-RestMethod "http://localhost:8080/diagnoses/$($job.id)"
```

## 实测结果与取舍

历史实验使用 Windows amd64、Go 1.27.1、MySQL 8.4、Redis 7.4。2 个 Worker、固定 10 ms 模拟诊断、1 KiB 输入，每轮 100 请求、最多 16 并发，每配置 3 轮。下列区间为每轮结果的最小与最大，样本采集于 Lua 收尾前。

| 配置 | 每轮完成数 | 完成/秒 | 终态观测 p95 |
| --- | ---: | ---: | ---: |
| Channel，容量 12 | 30–31 | 40.2–52.0 | 467–612 ms |
| Redis，同容量 12 | 39–40 | 26.6–29.4 | 1,092–1,214 ms |
| Redis，原生容量 1000 | 100 | 29.6–34.3 | 1,635–1,871 ms |

同容量时 Channel 完成速率较高。Redis 承担了额外的数据库事务和网络往返，原生容量也允许更多请求排队。完成速率包含排空，延迟含轮询等待。这些数据描述本机短突发实验。历史外层命令退出码 1 的排查及未验证边界见 [工程记录](docs/engineering/queue-results.md)。

## 验证与工程文档

```powershell
go test ./...
go vet ./...
```

- [入门理解版](docs/engineering/queue-intro.md) 和 [面试深入版](docs/engineering/queue-interview.md)
- [性能与真实依赖测试复现](docs/engineering/queue-reproduce.md)
- [阶段验证、测试范围及原始数据](docs/engineering/queue-results.md)
- [日志诊断演示](docs/demo.md)
