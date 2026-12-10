# 诊断任务可靠队列增量设计（已确认，实施差异见文末）

日期：2026-12-10。目标：工程可靠性、可复现性能验证，以及能结合源码讲清楚的 Go 后端实践。

## 0. 当前阶段与原版保留

当前只完成架构调查、验证尝试和设计；尚未实现 Redis、迁移、压测程序，不能宣称改造完成。
原版基线为 Git 提交 `454b0be`（调查开始时工作区干净）。保留现有 executor、Repository API、HTTP 请求及响应约定；不复制整份项目，不覆盖原版实现。
后续用 `QUEUE_BACKEND=channel|redis` 切换；默认 channel。可靠路径要求 MySQL，禁止 redis+memory 的组合。
同一个数据库不能混跑两种队列模式，否则旧版启动恢复会破坏可靠队列状态。对照测试使用隔离数据库；正式切换先停止旧实例、排空任务再启用新模式，回滚亦先停机排空。

## 1. 现有架构与代码证据

| 环节 | 当前源码 | 行为与风险 |
| --- | --- | --- |
| HTTP 创建/查询 | `internal/http/diagnosis_handler.go:29`、`:55` | POST 返回 202，GET 查询状态；Handler 依赖具体 Service |
| 创建任务 | `internal/service/diagnosis_service.go:43`、`:92`、`:122` | 先 CreateIfAbsent，再 Submit；中间进程退出会遗留 pending |
| Worker Pool | `internal/executor/diagnosis_executor.go:34`、`:53`、`:72` | 有界 Channel；非阻塞 Submit，满时拒绝；Mutex 协调 Submit/Stop |
| 并发配置 | `cmd/server/main.go:111` | 固定容量 10、Worker 2，仅限制本实例 |
| 状态执行 | `internal/service/diagnosis_service.go:158`、`:181` | 读取副本→Start/Complete/Fail→Save；没有数据库级 CAS |
| MySQL 保存 | `internal/repository/mysql_diagnosis_repository.go:60` | UPSERT 无条件覆盖状态；对象内状态机不能防止跨实例竞争 |
| 启动恢复 | `cmd/server/main.go:96`、`internal/repository/mysql_diagnosis_repository.go:75` | 全局 pending/running→failed，明确仅适用于单实例 |
| 模型抽象 | `internal/diagnostic/deepseek.go:15` | 已有 Analyzer 接口，可注入模拟实现，无需真实 API |
| 停机 | `cmd/server/main.go:177`、`internal/executor/diagnosis_executor.go:100` | Stop 排空队列，但服务仅等待 5 秒；模型超时可达 45 秒 |

已有测试覆盖 Channel 满载、并发上限、取消、超时、Stop、Service 和 HTTP；MySQL 测试创建随机数据库，未设置 `AIOPS_TEST_MYSQL_PASSWORD` 时跳过。已有子进程强退测试验证的是“重启后标失败”，不是自动恢复成功。
`simulated` 当前为固定结果路径，没有可配置诊断耗时，不适合直接推导有意义的吞吐量。

## 2. 技术方案与取舍

推荐 **MySQL 事务 outbox + Redis Stream 消费者组 + MySQL 租约/CAS**。MySQL 是任务事实源；Redis 负责唤醒和分发。保留原 Channel 路径作对照，两者复用 Analyzer。

备选：

1. 直接 INSERT MySQL 后 XADD：改动少，但任一步骤超时/崩溃都会产生双写不一致；补偿最终仍需要持久化待发送记录，不采用。
2. 单用 MySQL 扫描任务：组件更少，是合理的真实替代方案，但不满足本次 Redis Stream 学习目标，作为文档比较对象。

新增一个 Redis Go 客户端依赖和一个本地 Compose 测试环境。复用现有 MySQL 驱动，不增加 Kafka、调度平台、分布式事务框架或独立微服务。客户端版本以实施时实际可获取且通过测试的版本为准，不预先修改 go.mod。

## 3. 最小数据模型

新增 `003_reliable_queue.up.sql`，只给 diagnoses 增加执行控制字段并新增 outbox：

- diagnoses：`attempt`、`execution_version`、`lease_until`、`next_attempt_at`、`last_error`。版本单调递增；时间统一使用 MySQL UTC 时间，避免应用时钟偏移。
- outbox：`diagnosis_id` 唯一键、`dispatch_version`、`next_publish_at`、发送租约与更新时间。每个逻辑任务一行，不为每次重试创建新任务。
- 为待发送时间、状态/租约/重试时间建立索引；扫描限制批量，避免全表扫描和无界内存。
- Stream 消息只存 schema_version、diagnosis_id、dispatch_version，不复制用户日志；任务输入从 MySQL 加载。

Repository 原接口保留给原路径；新增小范围可靠任务存储接口，显式接收 context，负责事务创建、领取、续租、条件完成/重试及 outbox 调度。所有方法检查 RowsAffected，0 行代表未持有执行权，不能当成功。

## 4. 执行流程

1. HTTP 校验及事故检查后，在**同一个 MySQL 事务**中写入 pending 诊断和 outbox；提交后返回 202。Redis 断开不回滚已持久化的受理。
2. 每个实例运行小批量 dispatcher。用数据库短事务取得 outbox 发送租约，事务外 XADD，成功后按 dispatch_version 条件更新 next_publish_at。
3. XADD 成功而更新 outbox 失败时允许再次发布，消费者按任务 ID 幂等。发送租约过期允许其他 dispatcher 接管。
4. 初始化组 `XGROUP CREATE ... 0 MKSTREAM`，同一组、每实例唯一 consumer 名。固定 W 个消费 Worker，每次最多领取一个消息，先拿执行槽再读，避免大量消息在本地排队导致误回收。
5. 读取消息后检查数据库。终态任务直接 ACK；尚在租约内或未到重试时刻的任务不调用 Analyzer，可 ACK 这条通知，由 outbox 后续补投。
6. 使用原子条件 UPDATE 领取 pending 或租约过期 running，要求 `attempt < max_attempts`，递增 attempt 和 execution_version，写入 lease_until。attempt 定义为成功领取次数，崩溃也占用次数。只有成功领取的实例执行。
7. 每次执行带超时；心跳按 `(id, execution_version, running, 未过期租约)` 条件续租。续租失败取消执行；旧 Worker 即使继续返回，条件完成也必须失败。
8. 成功：先按版本及有效租约写 completed/result，并在同一事务停用 outbox；提交后 XACK。失败：同样按版本和租约写 pending/next_attempt_at，更新 outbox 的下次发送时间；超限写 failed 并停用 outbox。提交成功后才 ACK。
9. 数据库错误、提交结果不明、进程取消：不 ACK。重新读取事实源后再决定操作，不能调用原版无条件 failDiagnosis。
10. 回收协程用 `XAUTOCLAIM` 扫描 PEL，持续推进返回 cursor；数据库租约才是执行权依据，Redis idle 时间不是锁。领取的消息也通过相同固定执行槽处理，不能再开启无界 goroutine。

恢复时若发现 `running + 租约过期 + attempt >= max_attempts`，以读取到的 execution_version、状态和过期租约作条件，原子写 failed 并在同一事务停用 outbox，提交后 ACK。由此保证最后一次执行中强退也会终结，不会产生第 4 次调用；增加专门的子进程故障用例。该规则来自设计审阅，属于实施选择。

建议初始参数（均为待测试配置，不是性能结论）：Worker 2、任务超时 45 秒、租约 60 秒、心跳 10 秒、PEL 回收 idle 90 秒、最多尝试 3 次、指数退避 1/2/4 秒并设上限。构造时校验参数关系；单元测试用受控时钟/同步点，真实集成测试可缩短时长。

## 5. 一致性、恢复与局限

保证目标是 **至少一次通知 + 幂等持久化结果**，不承诺大模型调用恰好一次。

| 故障窗口 | 恢复依据 | 必须验证的断言 |
| --- | --- | --- |
| 事务提交前强退 | MySQL 原子回滚 | 不出现任务无 outbox |
| 提交后、XADD 前强退 | outbox 扫描 | 最终执行，不永久 pending |
| XADD 成功但发送方超时 | 重发及领取 CAS | 可重复通知，有效租约内仅一个执行者 |
| 执行中强退 | PEL 回收 + 租约到期 + outbox | 其他实例恢复，attempt 增加 |
| 完成提交后 ACK 前强退 | completed 事实源 | 重投只 ACK，不再调用 Analyzer |
| 分析失败/超时 | DB 持久化 attempt 和 next_attempt_at | 退避重试，达到上限稳定 failed |
| 旧 Worker 暂停后恢复 | execution_version/lease 条件写 | 不能覆盖新执行者结果，也不能误标 failed |
| Redis 重启丢失消息/组 | 非终态 outbox 定期补投、重建组 | 即使 PEL 消失仍可恢复 |
| MySQL 不可用 | 不 ACK，停止产生执行副作用 | 恢复后继续，不将依赖错误计作业务失败 |

outbox **保留至任务终态**，成功发送只是延后下次发布，不删除待办；这样不仅能修补第一次双写，也能修补 Redis 消息丢失。重发周期不小于正常执行租约，降低重复流量。Dispatcher 领取时同时检查任务终态、下一次尝试和有效执行租约。

租约到期后，暂停的旧进程仍可能与新进程同时进行外部调用；CAS 只能防错误落库，不能撤销已经发出的网络请求。对于不可重复副作用，必须由下游支持幂等键或 fencing；本项目诊断视为可重复计算，记录重复调用成本。这也是“避免重复执行”的可实现边界。

Stream 不自动限制全局并发；总执行并发约等于实例数×W。当前仅限制每实例 W，不引入全局 Redis 信号量；文档解释容量规划及下游限流。Redis 设置 AOF 和 noeviction；数据仍可能因机器/磁盘故障丢失，不能把 AOF 当成跨系统事务。

初版不在消费路径盲目 MAXLEN 裁剪，防止删除未确认消息。提供独立维护方法：确认只有预期消费者组、依据组消费进度和最小 pending ID 保守裁剪；终态 outbox 按保留周期清理。未实现维护脚本前明确长期运行存在磁盘增长问题，不声称生产完备。
重试耗尽的 failed 记录保存在 MySQL，可查询 last_error；暂不引入第二个死信 Stream 和自动重放 API。

Redis 模式禁止调用 FailInterrupted；启动不得改写其他实例运行中的任务。启动校验迁移、Redis 配置、消费者命名及依赖；停机停止受理/dispatcher/新读取，取消并等待执行，未提交结果不 ACK，交给恢复路径。

## 6. 可复现压测方案

两层对照，所有场景禁用真实 DeepSeek，工具显式注入模拟 Analyzer，不读取 API key：

- 调度微基准：原 Channel Worker Pool 的 Submit/完成路径，排除数据库；与完整 Redis 可靠链路的结果分开报告，不能直接当成架构加速倍数。
- 端到端：Channel+MySQL 与 Redis+MySQL 使用相同 HTTP API、日志输入、报告校验、Worker 数量、数据库连接池和模拟耗时。单实例比较开销，多实例另外比较扩容，不混为单实例改进。

模拟服务支持固定延迟、确定性长尾、按任务/尝试编号失败和超时；返回能通过 Report.Validate 的固定结构。种子固定，日志 1 KiB/16 KiB；延迟 0/10/100 ms；Worker 1/2/8；客户端并发 1/8/32；积压和短突发分别记录。先跑最小组合验证，再选代表组合，不跑无意义笛卡尔积。

每组预热 5 秒、测量 30 秒、至少 3 次；记录提交数、202 数、拒绝数、完成数、失败数、未终态数、模拟调用数、重复调用数、恢复耗时。HTTP 受理延迟和提交到终态延迟分别统计 p50/p95/p99/max；包含轮询采样误差说明。超时和未完成任务单列，不能只对成功任务报漂亮分位数。

吞吐量分别报告“受理/秒”和“终态完成/秒”，测量窗口与排空窗口分开。显式统计 Channel 拒绝，不能把拒绝请求算完成；Redis 积压不能算吞吐提升。记录 CPU、内存、goroutine、连接池等待、Stream 长度、PEL、数据库版本、Go 版本、操作系统、CPU 型号及配置。

脚本保存原始 JSON/CSV、完整命令、开始结束时间、提交 hash、配置、退出码；报告从原始文件生成，失败/跳过不填 0、不填估算值。不用单次 ns/op 推导生产 QPS，不把 Redis 的可靠性收益描述成必然性能提升。

## 7. 分阶段交付与验收

| 阶段 | 改动 | 验收及记录 |
| --- | --- | --- |
| 0（当前） | 架构调查、设计及原版验证记录 | `go test ./... -count=1`；区分跳过/失败/通过 |
| 1 | 模拟 Analyzer、Channel 基准、端到端负载脚本、参数配置 | 模拟诊断单测、原有回归、基线真实数据及原始输出 |
| 2 | 数据迁移、事务 outbox、租约/CAS 存储 | MySQL 实测事务回滚、竞争领取、续租和过期版本拒写 |
| 3 | Stream 客户端、组/ACK/回收/重试、入口切换 | Redis+MySQL 集成、两实例竞争、原 Channel 回归 |
| 4 | 子进程强退及依赖故障、真实对比压测 | 故障矩阵逐项断言，记录实际恢复与重复调用 |
| 5 | 中文学习文档、结果对照、源码索引 | 检查命令可复现、来源可追溯、无未实测数字 |

每阶段保存 `docs/engineering/` 下的变更和验证记录，先写关键行为测试再实现；集成测试缺少依赖时本地明确 skip，专用集成入口必须失败退出，CI 不得假绿。测试只操作随机名称测试库/Stream，不停止用户现有容器或清空已有 Redis。
执行 `go test ./...`、`go test -race ./...`、`go vet ./...`；若平台不支持 race，原样记录原因，不视为通过。故障测试由父进程等待子进程明确阶段信号后强退，不靠猜测 sleep。清理只针对本次创建的资源。

## 8. 中文学习文档提纲与面试追问

最终补充源码定位（以完成后的实际行号为准）：请求→事务→dispatcher→XREADGROUP→领取→分析→条件写→ACK；结合上述故障表解释为什么这样排序。

- Channel、Worker Pool 和 Stream 各解决什么？为什么加 Stream 后仍需要本地并发控制？参见当前 executor 的 worker/Submit。
- Go Mutex 能保护多个服务实例吗？为什么领域 Start() 返回 true 仍然可能重复执行？参见当前 runDiagnosis 和 Save。
- ACK 与业务提交顺序错了会怎样？PEL 与重试次数为什么不能混用？参见未来消费者及持久化 attempt。
- 为什么 Redis 锁不足以阻止旧结果落库？用旧版本 UPDATE 影响 0 行的测试讲解 fencing。
- outbox 为什么仍可能重复发布？Redis 丢了已发送消息怎么办？解释至少一次和事实源补投。
- 实例越多是否越快？区分模拟服务时间、MySQL 写放大、连接池、下游限流与排队延迟。
- p99 怎么测？拒绝/超时是否纳入？解释负载模型、排空时间、闭环发压限制和幸存者偏差。
- 哪些可靠性没有实现？跨机房灾备、下游恰好一次、全局限流、任意 Stream 多组裁剪均不在本轮承诺内。

## 9. 官方语义参考

- [XREADGROUP](https://redis.io/docs/latest/commands/xreadgroup/)：消费者组读取与 pending。
- [XACK](https://redis.io/docs/latest/commands/xack/)：确认从 PEL 移除，不等同于删除 Stream 数据。
- [XAUTOCLAIM](https://redis.io/docs/latest/commands/xautoclaim/)：按 idle 回收并推进游标；Redis 6.2 起支持，测试环境优先使用支持该命令的固定版本镜像。

以上为设计方案，不是已经实现或实测得到的行为。

## 10. 已确认的实施补充

- Redis 受理上限是全库未终态任务数，默认 1000。同一个 MySQL 事务锁定唯一容量行，检查 outbox 行数并写任务与 outbox。满时返回 503，客户端退避。多个实例共享此限制，部署须统一配置。终态事务释放容量。数据库故障返回依赖错误。
- 公平对照用相同 Worker 数与相同最大在途任务数（Channel 缓冲加执行槽）；另测 Channel 默认 10+2 和 Redis 默认 1000。分别报告拒绝、受理和完成，配置标签随结果保存。
- dispatcher 用短事务锁定到期行并递增 dispatch_version，同时将下次发布时间置为发送租约截止。Redis I/O 在事务外。发送成功仅用该版本更新补投时间；任务重试事务也递增发布版本，防止迟到的发送确认覆盖重试时间。领取和完成锁顺序保持一致。
- 畸形消息、未知 schema_version、无对应任务记录日志并 ACK。Redis 仅写任务标识，业务来源在 MySQL，未知版本任务仍可通过 outbox 补投。滚动升级须保持消费者兼容。
- 消费循环遇到 NOGROUP 自动重建组。分别注入运行中删组及 Redis 重启故障，验证服务进程未重启且任务终态可达。
- 仅用 Go、MySQL、Redis 和本地测试容器。交付两份中文学习文档。

## 11. 实施与设计的差异

最终代码以固定执行租约配合有界分析时长，无心跳。执行字段放在 outbox，终态事务删除 outbox 行。只支持一个 Stream 消费者组，ACK 后尝试删除消息。当前实测是短突发，不是第 6 节规划的全套稳态矩阵，记录见 [实测报告](../../engineering/queue-results.md)。
