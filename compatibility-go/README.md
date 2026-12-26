# 组件组合运行时兼容性验证

2026-12-25 在 darwin/arm64 上使用 Go 1.25.13 和独立 Docker Compose 项目实测。独立模块的 10 个顶层 Go 用例全部通过，六个服务端组件均取得实测结果。补丁版本、镜像标识及平台见[运行版本](evidence/broker-db-versions.txt)和[镜像清单](evidence/images.json)。业务发布验收还需要目标服务的实际产物、历史数据及部署拓扑。[组件版本基线](../spec.md#组件版本基线) · [验收方案](../runtime-compatibility.md)

| 实测组合 | 结果与判据 |
| --- | --- |
| go-zero 1.7.3、grpc-go 1.75.1、Protobuf Go 1.36.10 | 同一请求经过 go-zero 路由和真实回环 RPC。成功请求返回 SERVING，未知服务映射为 HTTP 404。独立路由用例也验证了 405 与 Allow。大整数 ID 与显式零值往返通过。[基线实测](evidence/baseline-stack.txt) |
| goctl 1.7.3、protoc 29.3、protoc-gen-go 1.36.11、protoc-gen-go-grpc 1.5.1 | 两次独立生成 API 和 RPC 的输出逐文件相同，生成的 RPC 包编译成功。golangci-lint 2.6.2 检查含 integration 标签的模块，报告 0 个问题。[生成日志](evidence/codegen.txt) · [静态检查](evidence/lint.txt) |
| ent 0.14.5、MySQL 8.4.11、Redis 7.2.8 | ent SQL 驱动发起事务后回滚，业务行数为 0。提交后重复写入被唯一约束拒绝，行数为 1。Redis 在数据库写入后失效，重新从 MySQL 回填成功。[集成测试](evidence/integration.txt) |
| MySQL Outbox、Asynq 0.24.1、Redis、Asynqmon 0.7.2 | 业务输入与事件同事务提交。两次投递同一事件，暂时失败重试一次，最终只有一条完成凭证。永久错误归档。消费前通过 Asynqmon HTTP 接口查到对应队列，Inspector 读到 3 条待处理任务。[集成测试](evidence/integration.txt) |
| MySQL 计划配置、Asynq、Redis、Worker | 测试用计划源在线启停同一窗口的周期任务。停用后跨过下一触发点，周期投递计数保持不变。本次两次周期触发和一次手动补跑共处理三次，完成凭证为一条。[调度实测](evidence/integration.txt) |
| RabbitMQ 4.2.0（Erlang/OTP 27）、Go AMQP 客户端、MySQL | 收到发布确认后，消费者在数据库提交后、ack 前断开通道。再次领取的消息带有 redelivered 标志，业务键相同，完成凭证只有一条。[集成测试](evidence/integration.txt) |
| etcd 3.5.21 | 向租约绑定的键写入并回读实例地址，停止续期后观测到该键消失。[租约及采集探针](evidence/service-probes.txt) |
| Prometheus 3.5.0、Grafana 12.3.0 | 向独立 RabbitMQ 队列投递 3 条消息，Prometheus 和 Grafana 均读到 3，积压告警进入 firing。消费并确认后，两端均读到 0，告警解除。[告警与恢复](evidence/backlog.txt) |

## 复跑与取证

在本目录执行。使用 Go 1.25，将表中的生成器及静态检查工具加入 PATH。启动六个隔离服务后，待 MySQL、RabbitMQ 和 Grafana 就绪。Compose 仅将服务端口映射到本机回环地址。可用 COMPAT_REDIS_IMAGE、COMPAT_AMQP_IMAGE、COMPAT_GRAFANA_IMAGE 选择同一版本的镜像缓存。

```sh
docker compose up -d
sh codegen.sh
go vet -tags=integration ./...
golangci-lint run --no-config --build-tags integration ./...
go test -mod=readonly -tags=integration -count=1 -v ./...
python3 service_probes.py etcd prometheus grafana backlog
```

仓库的 [go.mod](go.mod) 与 [go.sum](go.sum) 记录实测 Go 依赖。测试数据使用独立业务键和队列名。完成后可在本目录运行 `docker compose down -v` 清理本次 Compose 数据。

## 验收边界

本轮使用针对组件编写的测试服务。HTTP 到 RPC 路由与 ent 到 MySQL 写入分别有证据，实际业务 RPC 的端到端写入与对外错误契约仍需用发布产物验证。未覆盖的故障场景包括历史库迁移与回退、缓存并发旧读回填、Redis 主从切换后丢失已确认任务、Outbox 自动补投耗尽、动态计划的 leader 故障接管、目标 RPC 实例摘流及旧版发布产物滚动回退。监控用例验证的是 Prometheus 规则状态和 Grafana 数据源查询，告警通知投递另需目标项目的通知路由。

动态计划测试直接修改隔离 MySQL 计划源，并调用 Asynq 的周期计划管理器。目标项目的管理 API、Beat 选主实现及跨实例接管仍需单独部署验收。
