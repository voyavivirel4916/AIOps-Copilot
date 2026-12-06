# 本机启动与三分钟演示

当前交付是单实例 Go 后端，支持 MySQL 保存诊断、内存队列执行任务、DeepSeek 生成结构化日志报告。没有自动日志采集，输入来自请求中的 log_text。

## 架构与数据流

```mermaid
flowchart TD
  Client[客户端] --> Handler[HTTP Handler]
  Handler --> Service[Service 业务流程]
  Service --> Repo[Repository 接口]
  Repo --> DB[(MySQL 或内存)]
  Service --> Queue[内存有界队列]
  Queue --> Worker[2 个 Worker]
  Worker --> Run[Service 诊断逻辑]
  Run --> Model[DeepSeek 适配器]
  Model --> API[官方模型 API]
  Run --> Repo
```

main 根据配置组装依赖。提交时先保存 pending 和日志，再入队，成功返回 202；Worker 调用 Service 保存 running、调用模型、验证报告并保存 completed/结果。执行错误会尝试保存 failed，数据库故障可能使失败状态也无法保存。GET 读取当前记录，查到就返回 200，诊断是否成功看正文 status。

## 环境与数据库

已使用 Windows PowerShell、Go 1.27.1、MySQL 8.4.13 验证。本机示例路径为 D:/Code/Go/AIOps-Copilot、D:/mysql/Server。启动脚本把 Go 缓存放在 D:/GoCache。其他电脑需按安装路径调整。

先停止使用同一数据库的旧 Go 实例，即使端口不同，也不支持同时运行。MySQL 保持运行。

仅首次建库时，在 mysql 客户端执行下面三条。已有完整表结构请跳过，002 不能重复执行。

```sql
source D:/Code/Go/AIOps-Copilot/migrations/001_core.up.sql
source D:/Code/Go/AIOps-Copilot/migrations/002_diagnosis_log.up.sql
source D:/Code/Go/AIOps-Copilot/migrations/seed.sql
```

已有旧表但缺 log_text 时，先 USE aiops_copilot，再只执行 002。可以用 SHOW COLUMNS FROM aiops_copilot.diagnoses LIKE 'log_text'; 检查。种子服务 svc-001 必须存在。

## 启动与真实模型演示

第一个 PowerShell 窗口执行，保持运行。

```powershell
Set-Location 'D:\Code\Go\AIOps-Copilot'
powershell -NoProfile -ExecutionPolicy Bypass -File examples/start_deepseek.ps1
```

脚本使用 MySQL、DeepSeek、8081，按需安全输入密码和 API Key。若继承到环境变量则不会再次提示；没有提示不代表已验证认证。配置文件 .env.example 只作说明，程序不会自动读取 .env。

观察 provider=deepseek、storage=mysql 和 server starting。/health 成功也不能证明模型 API 可用，需要完成下面的真实诊断。

第二个 PowerShell 窗口执行。

```powershell
Set-Location 'D:\Code\Go\AIOps-Copilot'
curl.exe -i http://localhost:8081/health
powershell -NoProfile -ExecutionPolicy Bypass -File examples/day4_demo.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File examples/day4_demo.ps1 -Insufficient
```

脚本每次生成新 ID，先创建事件再提交诊断并轮询结果。正常样例是人为编写的 MySQL 超时日志，没有真的使 MySQL 超时；模型调用和保存是真实操作。信息不足样例也可以 completed，表示分析完成，不表示发现了故障。模型文字可能变化，检查字段、原文引用和结论是否克制。

保留脚本输出的诊断 ID，等 completed 后在服务窗口按一次 Ctrl+C，正常退出后重新启动，再查询同一 ID。不要重新 POST。

```powershell
# 替换为本次输出的实际 ID
curl.exe -i http://localhost:8081/diagnoses/diag-实际ID
```

预期 200，仍能读取 completed 和原报告。MySQL 保存了记录，但内存任务不持久化。

## 一条可复现的失败与日志定位

在客户端执行查询不存在的诊断，不调用模型、不修改业务数据。

```powershell
$missing = 'missing-' + [Guid]::NewGuid().ToString('N')
curl.exe -i "http://localhost:8081/diagnoses/$missing"
```

预期 HTTP 404 和 not_found。复制响应头 X-Request-Id，在服务窗口找到相同 request_id，核对 method=GET、path 中的 ID、status=404、error_code=not_found。

request_id 对应一次 HTTP 请求。后台模型失败日志目前使用 diagnosis ID，需要按诊断 ID 继续查；尚未打通全链路 request_id。访问日志和主流程使用 JSON，Gin 启动输出与部分 Worker 错误日志仍是文本。

| 现象 | 优先检查 |
| --- | --- |
| 端口占用，http listener failed | 同端口旧 Go 进程，回原窗口正常停止 |
| database connection failed | MySQL 服务、地址、数据库名和凭据 |
| schema is outdated | 是否应用 002，是否选中正确数据库 |
| POST 400 | 必填 ID、DeepSeek 模式 log_text、长度与 JSON |
| POST 409 | 已有相同 ID，重新诊断使用新 ID |
| GET 404 | 路径 ID 是否正确、是否曾创建、存储是否为 memory |
| GET 200 且 failed | 按诊断 ID 查 Worker 错误，也可能是重启恢复标记 |

模型错误、超时和伪造证据的本地模拟测试如下，不消耗真实模型额度。

```powershell
go test ./internal/http -run '^TestHTTPLogDiagnosisLifecycle$' -v -count=1
go test ./internal/service -run '^TestDiagnosisModelTimeoutIsSavedAsFailed$' -v -count=1
```

## 当前版本检查

```powershell
$env:GOCACHE = 'D:\GoCache\build'
$env:GOMODCACHE = 'D:\GoCache\mod'
$env:GOTMPDIR = 'D:\GoCache\tmp'
New-Item -ItemType Directory -Force $env:GOTMPDIR | Out-Null
go test ./... -count=1
go vet ./...
```

每条命令之后立即查看 $LASTEXITCODE，预期 0。没有 AIOPS_TEST_MYSQL_PASSWORD 时，真实 MySQL 测试会跳过，不能记为真库通过。真库用例使用每次新建的 aiops_test_ 随机库并清理，需要建库/删库权限。已有 Day 2/3 用户实测证据，但新增日志字段的当前真库回归仍需另行运行确认。race 检查前提见 README，不把普通测试当作 race 检查。

## 三分钟讲解顺序

1. 0:00–0:30，说明输入日志、输出带证据的诊断报告，展示架构图。
2. 0:30–1:30，提交一个样例，解释 202 与 pending，展示最终报告。提前保留成功结果，API 等待时间不保证固定。
3. 1:30–2:00，用原 ID 查询，展示重启后结果仍存在的记录。
4. 2:00–2:30，运行不存在 ID 的 GET，用响应 request_id 对上 404 日志。
5. 2:30–3:00，说明以下边界及 AI/本人分工。

## 当前边界

- 单实例。重启在 Worker 启动前把 pending/running 标为 failed，不自动续跑；不能用于多个实例共享任务库。
- HTTP 和 Worker 收尾共用约 5 秒，模型调用上限 45 秒，退出时不保证任务能完成。
- 没有自动重试、持久化消息队列、认证或权限控制，当前用于本机演示。
- 报告验证格式、字段和原文引用，不能保证推理正确，不能据此自动执行运维操作。
- /health 是基本存活检查，没有逐次检测数据库或模型供应商。
- AI 编写主要实现与测试；学习者定义场景、审查行为、运行真实验收并解释边界。独立 Go 书写仍在练习。

