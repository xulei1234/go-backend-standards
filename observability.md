# 日志、指标与告警

[开发入口与版本](spec.md) · [交付检查](spec.md#交付检查)

## 日志

### 日志包和格式

go-zero 服务统一使用 `github.com/zeromicro/go-zero/core/logx`。`pkg/log` 负责组装上下文字段、脱敏和第三方日志适配，复用 `logx.Logger`。框架完成初始化后不再初始化第二套全局日志器。Asynq 自身的 `Logger` 也接入同一输出，适配器需保留调用位置与级别语义。

```yaml
Log:
  Mode: console
  Encoding: json
  Level: info
```

生产容器向标准输出写单行 JSON，由采集器集中管理留存、轮转和访问权限。调试用 `debug`，正常完成用 `info`，可恢复异常用 `info` 加 `outcome=retry` 并计数，系统故障和最终失败用 `error`。如需区分慢调用，可使用框架的 `slow` 记录。禁止在处理请求或任务时调用 `Fatal`、`os.Exit`、`fmt.Printf`。

| 字段 | 类型与来源 | 约定 |
| --- | --- | --- |
| `@timestamp`、`level`、`caller`、`content` | logx 输出 | 采集后统一为 UTC，`content` 用稳定的操作名，如 `order.close` |
| `service`、`env`、`version` | 启动配置或采集器注入 | 标识进程、环境、部署版本 |
| `trace`、`span`、`request_id` | 链路中间件、入口生成或校验后透传 | 活跃 Span 由 logx 从上下文提取，缺失时不伪造 |
| `outcome`、`duration_ms` | 字符串、整数 | 成功、跳过、重试或失败，记录单次执行耗时 |
| `http_method`、`route`、`http_status`、`rpc_method`、`grpc_code` | 协议边界按需写入 | 路由用模板，避免原始 URL 和查询串 |
| `task_id`、`task_type`、`queue`、`retry_count`、`event_id` | Asynq 上下文与任务契约 | 区分任务实例、已重试次数和跨投递稳定的事件 |
| `error_kind`、`reason` | 分类名与脱敏说明 | 只在异常或跳过时补充，限制长度 |

请求入口校验或生成 `X-Request-ID`，经 gRPC metadata 白名单透传。由请求触发的事件在 Asynq 载荷中显式携带 `request_id` 和 `event_id`。定时扫描以计划名称和窗口标识关联，需要链路关联时附带经过校验的 `traceparent`，消费端开启新的处理 Span 并关联来源。禁止把原请求的截止时间、身份令牌或整个 Context 序列化进队列。

在任务中间件中记录一次执行结果，示例省略字段提取。`logx.WithContext` 只自动携带框架支持的上下文字段，其余需显式绑定。

```go
logx.WithContext(ctx).Infow("order.close",
    logx.Field("task_id", taskID),
    logx.Field("task_type", taskType),
    logx.Field("queue", queue),
    logx.Field("retry_count", retryCount),
    logx.Field("event_id", eventID),
    logx.Field("outcome", "success"),
    logx.Field("duration_ms", time.Since(start).Milliseconds()),
)
```

采集后示例，`retry_count=1` 表示第一次重试。

```json
{"@timestamp":"2026-12-21T02:30:03.120Z","level":"info","caller":"logic/close.go:48","content":"order.close","service":"mqueue-job","env":"prod","version":"1.3.0","request_id":"req_01","task_id":"task_02","task_type":"order:close:v1","queue":"critical","retry_count":1,"event_id":"evt_01","outcome":"success","duration_ms":36}
```

### 记录位置与脱敏

同一进程内一次失败只记一条详细错误。由 RPC 拦截器、HTTP 统一出口或任务中间件集中记录，内部只返回保留原因的错误。已由下游记录的根因，上游只记调用结果、协议状态和关联标识。启用自定义日志前检查框架默认访问日志、慢 SQL、请求体日志和 Asynq 错误回调，避免重复输出。

禁止记录密码、令牌、Cookie、DSN、完整手机号、原始请求体、任务载荷、SQL 参数。Asynq 会保存失败原因，返回给它的错误也须脱敏。排错按 `request_id → event_id → task_id` 关联投递、执行和重试，业务标识按授权查询。

## Metrics 接入

新服务从进程装配处启用一套受控指标出口。go-zero 使用项目锁定版本的 Prometheus 配置，原生 RPC、任务进程和自定义组件复用同一注册表，每个指标只注册一次。先抓取现有输出和核对类型，缺失时再补中间件、拦截器或采集器。注册冲突在启动阶段报告。测试用独立注册表。

本地可在同一配置文件增加以下片段，端口按进程分配，启动后核对监听地址。发布时仅对受信采集网络开放，按部署身份或受控代理限制访问。采集目标登记服务、环境、实例、版本、路径和负责人。

```yaml
Prometheus:
  Host: 127.0.0.1
  Port: 19101
  Path: /metrics
```

| 启用能力 | 应观测的结果 |
| --- | --- |
| 通用进程 | 实例可用性、CPU、内存、Go 堆、GC、goroutine，结合资源限制识别饱和 |
| HTTP | 按方法、路由模板和状态统计请求量、失败、超时、并发、耗时。未知路由归入固定值 |
| RPC 客户端和服务端 | 按方向、方法和标准状态统计请求、延迟、取消、重试，区分业务请求和调用尝试 |
| MySQL、Redis | 连接使用和上限、等待次数与时长、超时和错误，按需补充慢查询、缓存命中率、拒写与淘汰 |
| RabbitMQ | 发布确认与退回、等待与未确认消息、重投、死信及活跃消费者 |
| 外部调用和通知 | 按依赖或渠道统计受理、拒绝、超时、限流、耗时和待补偿量 |
| 关键业务 | 从权威结果记录完成量、失败率、端到端完成时间及超期量，约定分母、时间窗口和责任人 |

框架内置指标保留实际单位，例如 go-zero 的 `http_server_requests_duration_ms` 使用毫秒，显示为秒时先换算。接入前抓取 `HELP`、`TYPE` 和样本。自定义指标计数用 Counter 和 `_total`，当前存量用 Gauge，耗时用 Histogram 与 `_seconds`。桶覆盖业务时限、正常区间和超时边界，跨实例按桶汇总后计算分位值。每项定义单位、采集位置、有限标签及组合上限。禁用原始 URL、用户、租户、任务 ID、错误文本等无界标签。请求标识和追踪标识通过日志定位。高频成功日志可按约定采样，保留错误、审计和关键状态证据。按峰值和留存期限评估采集量。

## 指标验证

本地使用 `curl -fsS http://127.0.0.1:19101/metrics` 保存操作前后的可比样本。用已知数量的成功和拒绝请求，核对计数差值、状态、耗时桶和请求结束后在途量。变换资源 ID 验证标签数量稳定。核对重复启动或重复创建客户端时注册正常。验证缺失采样、实例不可达与零流量可区分。

启用 Prometheus 时从采集端核对目标、查询与应用数据，Grafana 看板使用同一口径。关键服务按[可靠性目标](performance.md)定义阈值、持续时间、告警接收人、处置入口和恢复条件。隔离环境触发异常并恢复，分别验证告警规则、通知送达和解除。

## 任务监控与处置

### 采集与看板

使用 Asynqmon 查看队列与任务状态。生产环境固定与 Asynq 兼容的版本，接入内网和鉴权，默认只读。按环境区分队列，重放、暂停、取消和删除需要独立授权与审计。监控页有可能展示载荷与失败原因，按生产数据管理。

用 Asynq Inspector 或匹配版本的 exporter 采集队列数据，应用在投递处、消费中间件和业务完成处补充指标，经 Prometheus 抓取，Grafana 展示，告警路由到任务负责人。go-zero 的进程指标不能代替队列和业务指标。下表为**建议自定义指标名**，接入 exporter 时以实际输出为准。

| 看板 | 建议指标 | 解释与数据源 |
| --- | --- | --- |
| 投递 | `task_enqueue_total`、`outbox_oldest_unsent_seconds` | 按触发来源和结果计数，关注最老未投事件的等待时间 |
| 队列 | `task_queue_size`、`task_queue_latency_seconds` | Inspector 按队列展示 pending、active、scheduled、retry、archived，延迟取最老 pending 的等待时间 |
| 消费 | `task_attempts_total`、`task_duration_seconds` | 每次执行计数和耗时直方图，区分成功、跳过、重试、永久失败，观察 P95、P99 |
| 终态 | `task_archived_total`、`task_overdue_total` | 当前归档量用 `task_queue_size{state="archived"}`（Gauge）。新增归档次数用独立归档事件累计（Counter），按单次归档事件去重。不能从轮询存量的差值推算新增量。业务超期另按事件和期限记录 |
| 调度 | `schedule_last_enqueue_timestamp_seconds`、`schedule_last_success_timestamp_seconds` | 分别从调度投递记录和持久化窗口结果获取，重启后恢复。另查缺失窗口和无数据情况 |
| 资源 | `task_workers_available`、`scheduler_leaders`、Redis 内存与拒写数 | 按队列统计存活消费者，按计划统计活跃调度器，结合连接池与 Redis 容量定位瓶颈 |

没有可靠归档事件源时不提供新增归档计数，改用存量阈值和业务逾期告警。`ErrorHandler` 可见单次执行失败，不能证明归档已写入。指标标签只使用 `env`、`service`、`queue`、`task_type`、`state`、`outcome` 等有限集合。任务 ID、订单号、错误原文和用户标识留在受控日志中。合法的未来任务留在 `scheduled`，不能用它们的数量直接推断积压。计算延迟关单是否逾期要比较 `due_at` 和实际关单时间。

### 告警与第一步行动

阈值按任务完成时限和正常峰值调整。下列数值供首轮试运行，低流量任务优先用绝对失败数和漏跑判断。

| 条件示例 | 首先检查 | 处理 |
| --- | --- | --- |
| 关键队列有待处理任务且消费者为 0 持续 1 分钟 | Job 心跳、队列名、暂停状态、Redis 地址和 DB | 恢复消费者或修正路由，再确认等待时间回落 |
| `critical` 最老等待超过 60 秒持续 5 分钟 | 吞吐、耗时分位数、下游限流、数据库连接池 | 下游有余量才扩容，必要时隔离慢任务 |
| 5 分钟内至少 100 次执行且失败占比超过 5% | 按类型、错误分类和发布版本聚合 | 修复依赖或回滚异常版本，避免集中重试 |
| 关键任务新增归档（有事件源时）、归档存量超过阈值，或最老未投事件超过 2 分钟 | 事件表、Redis 拒写、载荷版本、重试耗尽原因 | 核对业务状态，修复后按事件补投或重放 |
| 每分钟任务连续 2 个周期未入队，或调度器数量异常 | 时区、注册结果、选主状态、最近投递记录 | 恢复单一调度器，按窗口补跑 |
| 上次成功距今超过 2 个周期加允许耗时，或应有时间序列缺失 | 业务窗口、子任务结果和监控采集状态 | 区分漏跑、卡住和采集故障，按缺口修复 |

### 归档重放

1. 从告警定位环境、队列、任务类型和时间范围，用 `task_id` 找到 `event_id`，核对 MySQL 业务状态、外部回执和幂等记录。已经生效的操作禁止盲目重放。
2. 修复根因并确认消费者兼容。保留原事件 ID、业务到期时间或账期，小批量试跑。载荷损坏时从可信业务记录重建，登记原任务和新任务的对应关系。
3. 确认结果正确后限速分批恢复。观察下游容量、可用的归档指标和业务缺口，出现重复副作用立即停止。记录操作人、原因、范围、成功与失败数，最终以业务对账结果关闭告警。
