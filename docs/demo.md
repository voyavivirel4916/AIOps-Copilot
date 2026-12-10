# 本地运行与日志诊断

本文使用 Channel 和 MySQL 演示 DeepSeek 日志分析。日志由客户端通过 log_text 提交。Redis 模式见 [README](../README.md)。

## 环境与数据库

已使用 Windows PowerShell、Go 1.27.1、MySQL 8.4.13 验证。以下命令从仓库根目录运行。

先停止使用同一数据库的旧 Go 实例，即使端口不同，也不支持同时运行。MySQL 保持运行。

仅首次建库时，在 mysql 客户端执行下面三条。已有完整表结构请跳过，002 不能重复执行。

```sql
source migrations/001_core.up.sql
source migrations/002_diagnosis_log.up.sql
source migrations/seed.sql
```

已有旧表但缺 log_text 时，先 USE aiops_copilot，再只执行 002。可以用 SHOW COLUMNS FROM aiops_copilot.diagnoses LIKE 'log_text'; 检查。种子服务 svc-001 必须存在。

## 启动与真实模型演示

第一个 PowerShell 窗口执行，保持运行。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File examples/start_deepseek.ps1
```

脚本使用 MySQL、DeepSeek、8081，按需安全输入密码和 API Key。若继承到环境变量则不会再次提示；没有提示不代表已验证认证。配置文件 .env.example 只作说明，程序不会自动读取 .env。

观察 provider=deepseek、storage=mysql 和 server starting。/health 成功也不能证明模型 API 可用，需要完成下面的真实诊断。

第二个 PowerShell 窗口执行。

```powershell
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

## Channel 单实例演示的边界

- 本演示使用默认 Channel 模式。重启在 Worker 启动前把 pending/running 标为 failed，不自动续跑；不能用于多个实例共享任务库。
- HTTP 和 Worker 收尾共用约 5 秒，模型调用上限 45 秒，退出时不保证任务能完成。
- Redis 模式的重试与恢复方式见 [项目 README](../README.md#可靠路径)。服务未提供认证或权限控制，请在本机演示。
- 报告验证格式、字段和原文引用，不能保证推理正确，不能据此自动执行运维操作。
- /health 是基本存活检查，没有逐次检测数据库或模型供应商。
