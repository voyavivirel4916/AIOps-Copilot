# 本地复现

使用隔离 MySQL 8.4、Redis 7.4，应用 001、002、003 和 seed.sql，后续迁移用应用数据库执行。Redis 建议开启 AOF。启动参数见根目录 .env.example。

```powershell
go test ./internal/executor -run '^$' -bench '^BenchmarkChannel$' -benchmem -benchtime=1s -count=3
$env:AIOPS_QUEUE_TEST_DSN='root:本地测试密码@tcp(127.0.0.1:13306)/aiops_copilot?timeout=3s'
$env:AIOPS_QUEUE_TEST_REDIS='127.0.0.1:实际测试端口'
go test ./internal/queue -run '^(TestReliableQueue|TestStreamCleanup)$' -count=1 -v
```

运行 Redis 进程重启用例时，将专用 Redis 容器命名为 aiops-q-redis，设置 AIOPS_QUEUE_TEST_RESTART_CONTAINER 为该名称。测试会重启这个容器。未配置 DSN 时测试显式跳过。测试库需要 seed 中的 inc-002，避免与其他写入共用。

用 Go 启动服务，设置 STORAGE=mysql、DIAGNOSIS_PROVIDER=benchmark、SIMULATED_DELAY=10ms、DIAGNOSIS_WORKERS=2。三种配置轮流启动，确保前一次请求已处理完毕。每种配置重复三次。

| 标签 | QUEUE_BACKEND | 容量 |
| --- | --- | --- |
| channel-native | channel | DIAGNOSIS_CHANNEL_SIZE=10，加两个执行槽 |
| redis-fair | redis | DIAGNOSIS_CAPACITY=12，包含执行 |
| redis-native | redis | DIAGNOSIS_CAPACITY=1000，包含执行 |

```powershell
./examples/queue_load.ps1 -BaseUrl http://127.0.0.1:8080 -Label redis-fair -Requests 100 -Concurrency 16 |
  Set-Content result.json
```

脚本以最多 16 并发分批提交，提交窗口后开始轮询。POST 计时含客户端调度。终态延迟包含先完成整批提交再开始轮询的等待，属于观测上界。结果适合对比这个短突发场景，无法外推稳态容量。
