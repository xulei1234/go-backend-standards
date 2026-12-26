# 服务启动与本地构建

[开发入口与版本](spec.md) · [交付检查](spec.md#交付检查)

## 服务接入

### 进程装配

| 进程 | 主函数负责 | 目录示例 |
| --- | --- | --- |
| API | 加载 `rest.RestConf`，按选定结构装配本域 ent 或 RPC 客户端，构造 `ServiceContext`、`rest.MustNewServer`，注册路由、中间件和统一响应 | `app/order/cmd/api/` |
| RPC | 加载项目配置，创建监听器，用 `grpc.NewServer` 装配凭据和拦截器，注册生成的服务绑定并调用 `Serve` | `app/order/cmd/rpc/` |
| 任务执行器（Job 或 Worker） | 嵌入 `service.ServiceConf`，调用 `SetUp()`，构造 Asynq Server 并装配任务实际使用的业务依赖，执行 `Run(mux)` | `app/mqueue/cmd/job/` 或 `app/mqueue/cmd/worker/` |
| 静态周期调度器 | 初始化 `service.ServiceConf` 和时区，逐条注册，全部成功后执行 `Run()` | `app/mqueue/cmd/scheduler/` |
| 动态任务管理 API | 按 REST 入口装配 go-zero，注册计划管理和状态查询路由，按需开放手动触发 | `app/mqueue/cmd/scheduler/` |
| 动态周期调度器（Beat） | 初始化时区、计划读取与入队客户端，取得调度权后加载计划并持续同步 | `app/mqueue/cmd/beat/` |

配置从 `-f` 指定的文件加载。使用环境变量占位符时统一通过 `conf.MustLoad(*configFile, &c, conf.UseEnv())` 展开，启动时校验关键字段非空。仓库只提交样例，密钥、DSN、证书由部署环境注入。

### 配置与生命周期

- 新项目每个进程在 `etc/` 提供与启动参数一致的脱敏样例。订单 API 用 `order-api.yaml` 作样例，本地独立配置用 `order.local.yaml`，按进程目录区分并排除提交。显式 `-f` 优先于进程默认路径。环境变量只展开声明的占位符。配置中心按需启用，显式选择来源和环境，沿用项目已有优先级，避免跨环境静默回退。
- 启动时校验名称、地址、端口、必填凭据、池容量、超时、互斥来源和跨组件约束。按配置版本整体校验后发布只读快照。默认重启生效。支持热更新时仅更新声明可变项，失败时继续使用最近有效版本，记录版本和脱敏原因。切换连接时等待老请求结束再关闭旧池。
- 先建立日志和观测，再按依赖顺序初始化必要客户端、组装 ServiceContext、注册入口和处理器。每个成功步骤登记释放操作。必要依赖在启动期限内不可用时，逆序释放并以非零状态退出。可选依赖失败时降级相应功能并上报。初始化中途使用直接退出进程的函数会跳过延迟释放，须在持有资源前完成可能直接退出的检查。
- 存活检查只判断进程能否工作。就绪检查反映接收新工作的能力。API 和 RPC 完成监听、注册和必要依赖检查才就绪。Worker 确认消费路由与队列匹配，Beat 区分健康待命和持有调度权。探测仅返回必要状态，部署时限制访问。
- 收到退出信号先撤销就绪。HTTP 停止接收新请求并等待在途请求，Beat 停止注册和投递后再释放本实例租约。按下文关闭 RPC 和执行器，最后逆序关闭客户端、刷新观测数据。以项目停机预算限制总耗时，超时取消剩余工作，记录可恢复位置和原因。

## 本地目标

新项目使用 `make -C build <目标>`。根 Makefile 如存在只转发。存量项目复用等价入口、目标名和参数。命令失败返回非零，清理范围限项目构建输出。多服务使用受控服务清单映射进程目录、样例、配置、二进制和生成依赖。多目标显式枚举，未知服务名直接报错。

| 目标 | 使用条件及结果 |
| --- | --- |
| `help` | 列出本项目实际支持的目标、参数及默认服务 |
| `api`、`rpc`、`ent`、`generate` | 按启用的生成器分别实现，generate 只组合已有目标，单独 RPC 生成独立于 goctl |
| `build`、`run` | 编译选定进程到 `bin/<域>-<角色>`，run 使用本地配置在前台启动。按需增加全量构建 |
| `test`、`vet`、`lint`、`check` | 执行[本地检查](testing.md#提交前检查)。check 聚合常规必检项，跨模块逐个执行 |
| `fmt`、`clean` | fmt 仅格式化筛选出的自有源码。clean 只清理列出的产物 |
| `test-integration` | 有真实组件交互时用隔离配置执行集成测试。要求依赖时检查其就绪，缺失记录为未验证 |

## Makefile 参考

以下 `build/Makefile` 示例以订单域、默认启动 API 为例。纯 REST 保留 api 并将 generate 依赖缩减为 api。RPC 服务还需在 `cmd/rpc` 实现主函数并提供独立配置。启动任务进程时以 `app/mqueue/cmd/<角色>` 映射。目录和服务参数只取本地受信配置。

```makefile
ROOT := $(abspath ..)
DOMAIN := order
APP := $(ROOT)/app/$(DOMAIN)
API := $(APP)/cmd/api
RPC := $(APP)/cmd/rpc
SERVICE ?= api
SERVICES := api rpc
ifeq ($(filter $(SERVICES),$(SERVICE)),)
$(error unknown SERVICE)
endif
ifneq ($(words $(SERVICE)),1)
$(error select one SERVICE)
endif
CONF ?= $(APP)/cmd/$(SERVICE)/etc/$(DOMAIN).local.yaml
BIN := $(ROOT)/bin/$(DOMAIN)-$(SERVICE)
OWNED := app/order/cmd/api/order.go

.PHONY: help api rpc ent generate build run test vet lint check fmt clean test-integration
help:
	@echo "api rpc ent generate build run test vet lint check fmt clean test-integration"

api:
	cd "$(ROOT)" && goctl api go --api "$(API)/desc/$(DOMAIN).api" --dir "$(API)" --style go_zero --home "$(ROOT)/deploy/goctl"

rpc:
	cd "$(RPC)" && protoc -I . --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative pb/$(DOMAIN).proto

ent:
	cd "$(APP)" && go generate ./ent

generate: api rpc ent

build:
	cd "$(ROOT)" && go build -o "$(BIN)" "./app/$(DOMAIN)/cmd/$(SERVICE)"

run: build
	"$(BIN)" -f "$(CONF)"

test:
	cd "$(ROOT)" && go test ./...

vet:
	cd "$(ROOT)" && go vet ./...

lint:
	cd "$(ROOT)" && golangci-lint run ./...

check: vet lint test

fmt:
	cd "$(ROOT)" && goimports -w $(OWNED)

clean:
	rm -f "$(BIN)"

test-integration:
	cd "$(ROOT)" && go test -tags=integration -count=1 ./...
```

`SERVICES` 仅列出已实现启动入口的角色。`OWNED` 示例仅列出一个入口，按实际手写文件补齐。集成用例使用 `integration` 构建标签。仅在存在对应集成用例时提供该目标。每条 recipe 以 Tab 开头。按[提交前检查](testing.md#提交前检查)另验格式和适用的竞态检查。

### 本地启动

订单示例在 `app/order/cmd/api/etc/order.local.yaml` 配置以下本地值。分配可用回环端口，附加已启用的依赖配置。

```yaml
Name: order-api
Host: 127.0.0.1
Port: 18362
```

项目根执行 `make -C build run SERVICE=api`，自定义配置用 `CONF` 传绝对路径。按[订单查询场景](openspec-workflow.md#变更内容)，在另一终端用 `curl -i http://127.0.0.1:18362/api/v1/orders` 验证缺少身份时返回 HTTP 401。再用项目测试凭据查询本人无订单的样本，期望 HTTP 200、`code=0`、`data=[]`。生成器默认逻辑为占位，先按[业务实现](coding.md)完成用例再验收。结束时发送终止信号，检查端口释放与在途结果。

## 原生 gRPC 接入

启用 RPC 的服务端与调用方必须直接使用官方 grpc-go 及生成的 Go 绑定。禁止使用 zRPC 的服务端、客户端、配置类型、拦截器或生成脚手架。HTTP 继续使用 go-zero REST。项目自行定义和校验 RPC 配置，显式注入依赖。

| 位置 | 要求 |
| --- | --- |
| 服务端 | 在 `grpc.NewServer` 中配置 `grpc.Creds`、一元和流式拦截器。在 `Serve` 前通过生成的 `pb.RegisterOrderServer` 等函数注册获准服务。监听失败、注册配置无效或意外退出必须可定位。生产关闭反射 |
| 调用方 | 用 `grpc.NewClient` 和 `grpc.WithTransportCredentials` 创建通道，传给生成的 `pb.NewOrderClient` 等构造函数。由进程在 `internal/svc` 集中装配，按目标和身份复用 `ClientConn`，禁止逐请求建连。初始化失败或退出时由所有者关闭已创建的连接 |
| 拦截器 | 使用 grpc-go 的一元和流式拦截器。明确执行顺序，覆盖身份、方法授权、请求标识、期限、错误分类和脱敏观测。流式请求须把校验后的上下文传给处理器。业务用例仍按当前资源和动作授权 |

以下为订单服务及其调用方各自的 YAML 片段。字段由项目解析，时间单位为毫秒，地址与时限仅供示例。证书、私钥及受信根通过部署环境提供，片段省略凭据引用。

```yaml
# 订单服务端
Name: order-rpc
ListenOn: "0.0.0.0:2001"
UnaryTimeoutMs: 1800
ShutdownTimeoutMs: 15000
```

```yaml
# 调用方
OrderRPC:
  Endpoints: ["order-1.internal:2001", "order-2.internal:2001"]
  ServerName: order.internal
  UnaryTimeoutMs: 2000
```

### 地址解析与服务发现

同一目标只启用一种地址来源。启动时拒绝空地址、无效端口、冲突来源和无效超时。服务端监听地址与客户端可达地址分开配置。固定拓扑可以直接连接，无需部署注册中心。

| 拓扑 | 配置与验证 |
| --- | --- |
| 固定单地址 | 使用明确的直连目标，如 `passthrough:///order-1.internal:2001`。验证目标身份与可达性 |
| 固定多地址 | 用静态 resolver 向通道提供完整地址集，明确均衡策略，如 `round_robin`。禁止只取首个地址。逐实例验证可达、故障切换和恢复 |
| 动态发现 | 可使用 DNS、Kubernetes 服务或经批准的注册中心。明确解析器、地址更新与失效机制。区分服务虚拟 IP 与直接返回实例地址的解析方式，按实际流量路径验证负载分配 |

使用 etcd 时，由项目显式实现或接入注册、租约维护、注销和客户端解析。服务端与调用方约定同一环境和服务前缀，各副本独立登记可达地址。生产启用 etcd 身份校验、TLS 和前缀授权。验证租约失效、地址摘除及恢复。注册成功后仍须从调用方验证实际调用。

### 调用期限、重试与停机

1. **建连与就绪。** `grpc.NewClient` 创建通道时不执行网络 I/O。按依赖是否必需配置有界就绪探测，可使用获准的健康检查方法。可选依赖离线不得阻塞无关能力。禁止依靠 `WithBlock` 或 `WithTimeout` 为 `NewClient` 设置建连等待。
2. **一元调用。** 调用方从父上下文派生有截止时间的上下文，及时释放取消函数。服务端按方法限制最长执行时间。子调用不得延长上游期限，多次串行调用共用剩余预算并为返回预留时间。示例为 HTTP 3000 毫秒、客户端 2000 毫秒、服务端 1800 毫秒。
3. **流式调用。** 单独约定建立、空闲、最长存活和取消条件，避免套用一元超时。调用方提前退出时取消流，服务端响应取消、撤权和停机，释放上下游资源。已提交的数据不得因重连而盲目重放。
4. **重试。** 非幂等写入禁止配置自动重试或并行重复请求。幂等调用仅对明确的临时错误在剩余预算内有限重试，避免应用、RPC 和队列叠加重试。`grpc.WithDisableRetry()` 可关闭服务配置重试，仍可能发生传输层透明重试。写入结果不明时按业务幂等键查询原结果，无法核实则进入核对流程。
5. **摘流与退出。** 未就绪实例不得接收业务请求。停止时先撤销就绪、停止接收新工作，按实际网关、直连或发现路径验证摘流。Kubernetes readiness 不会自动摘除独立注册记录或关闭已有连接。调用 `GracefulStop` 等待在途请求结束，另设停机期限，超时调用 `Stop` 并取消剩余工作。确认处理器退出后释放下游依赖。记录最后一次新请求和在途结束时间。
6. **Job 停机。** 先停止领取新任务，等待在途任务完成或超时，再释放 RPC 客户端和连接池。终止宽限期应覆盖 Asynq 的 `ShutdownTimeout` 和清理耗时。每个进程只保留一套信号处理逻辑。
