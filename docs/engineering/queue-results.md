# 队列性能

在 Windows amd64、Go 1.27.1、MySQL 8.4 和 Redis 7.4 上运行短突发测试。每组使用两个 Worker，模拟分析耗时固定为 10 ms，输入为 1 KiB。每轮提交 100 个请求，每批最多 16 并发，每组重复三轮。样本采集于 Lua 清理改动前。
| 配置 | 三轮受理数 / 100 | 三轮完成数 | 受理/秒范围 | 完成/秒范围 | POST p95 范围 | 终态观测 p95 范围 |
| --- | --- | --- | --- | --- | --- | --- |
| Channel，容量 12 | 31 / 31 / 30 | 31 / 31 / 30 | 54.5–72.0 | 40.2–52.0 | 58.8–84.5 ms | 466.9–611.8 ms |
| Redis，容量 12 | 40 / 39 / 39 | 40 / 39 / 39 | 34.2–37.8 | 26.6–29.4 | 152.9–200.5 ms | 1091.6–1214.1 ms |
| Redis，容量 1000 | 100 / 100 / 100 | 100 / 100 / 100 | 56.5–73.2 | 29.6–34.3 | 211.5–275.3 ms | 1635.3–1871.0 ms |

按 nearest-rank 计算每轮 p95，再列三轮最小/最大。POST 覆盖所有提交，终态覆盖已完成任务。完成/秒包含提交、排空和轮询，受理/秒的分母为提交窗口。容量 12 的 Channel 即原生配置，因此同时用在两组对照。受理外的请求为 503，所有 202 最终完成。

相同容量下，Redis 方案承担了额外的 SQL 事务与 Redis I/O，受理与完成速率均低于 Channel。原生容量下，Redis 接下了这次突发的全部请求，排队和观测延迟随之上升。此实验未量化 CPU、内存、稳态极限或多实例扩容效益。轮询从提交完成后开始，观测延迟不能当成任务实际完成时延。

九份原始样本见 [evidence](evidence/)。外层启动及清理命令返回了 1，原因未确认。表中数值取自已保存的样本。

## 复现

准备隔离的 MySQL 8.4 和 Redis 7.4，按 [README](../../README.md) 应用迁移及种子数据。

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
