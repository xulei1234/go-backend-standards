# 新项目初始化

[开发入口与版本](spec.md) · [交付检查](spec.md#交付检查)

从[总规范](spec.md)取得版本和任务范围。默认一个仓库一个 Go module，按数据归属划分业务域。独立版本、独立发布且需要跨仓复用的模块才拆分 go.mod，分别锁定并测试消费者。存量项目以现有模块和实际启动入口为准。

## 从空目录开始

1. 检查工作区、已有 `go.mod`、工作区文件和仓库约定。新仓使用给定项目名，小写英文、数字及连字符组成短名。缺少英文标识时从需求提取简短业务名并记录原名。业务域取主体资源的英文单数，Go 包用小写标识符，进程名用 `<域>-<角色>`。重名时加上级业务域。
2. 模块路径依次取已有模块、仓库规定的导入路径、去掉协议和 `.git` 的可信仓库地址。仅有项目名时用 `example.com/<短名>` 在本地初始化。在对外分发前将临时前缀统一替换为正式路径，更新导入与 `go_package` 并复测。
3. 根据下表选择最小结构，仅创建启用能力的目录。在[项目入口](project-adoption.md#首次接入)登记模块路径和进程，引用已有的依赖清单与启动命令。
4. 按[代码生成](code-generation.md)准备依赖和生成入口，依照[TDD 的生成边界](tdd-workflow.md#代码生成边界)安排首次测试和生成。按[生命周期](service-lifecycle.md)装配启动。已有目录先比对差异，保留本地配置和手写实现。

以项目 `orders` 的单域 API 为例，在空项目根目录执行。已初始化模块时跳过初始化。`internal` 由生成器按需建立。

```sh
go mod init example.com/orders
mkdir -p app/order/cmd/api/desc app/order/cmd/api/etc build deploy
```

本域需要存储时加入 `app/order/ent/schema` 和 `app/order/migrations`。增加 RPC 时加入 `app/order/cmd/rpc/pb` 与独立配置。任务按下表增设角色。公共代码先放业务域内，第二个独立调用方出现时再按依赖方向提取。

## 目录与职责

按业务域组织服务，按进程独立构建。以下单仓示例包含订单 REST、RPC 和静态周期任务。独立仓库可将 `app/order/` 下的内容直接放在项目根目录。`order` 可替换为具体业务域，无需给每个服务创建空目录。

```text
.
├── go.mod
├── app/
│   ├── order/
│   │   ├── cmd/
│   │   │   ├── api/
│   │   │   │   ├── order.go                 # HTTP 启动入口
│   │   │   │   ├── desc/order.api           # 路由与请求、响应契约
│   │   │   │   ├── etc/order-api.yaml           # 配置样例
│   │   │   │   └── internal/
│   │   │   │       ├── config/              # 嵌入 rest.RestConf
│   │   │   │       ├── svc/                 # ServiceContext，装配 RPC 客户端
│   │   │   │       ├── handler/             # 解析、校验、统一写回
│   │   │   │       ├── middleware/          # 鉴权、请求标识
│   │   │   │       ├── logic/               # API 编排、DTO 转换
│   │   │   │       └── types/               # goctl 生成的 HTTP 类型
│   │   │   └── rpc/
│   │   │       ├── order.go                 # gRPC 启动入口
│   │   │       ├── pb/                      # order.proto、order.pb.go、order_grpc.pb.go
│   │   │       ├── etc/order.yaml
│   │   │       └── internal/
│   │   │           ├── config/              # 项目定义的监听、目标、期限和 TLS 配置
│   │   │           ├── svc/                 # 注入 ent、RPC、Redis 和 Asynq 客户端
│   │   │           ├── server/              # gRPC 到 Logic 的适配
│   │   │           ├── logic/               # 用例、权限、状态转换、事务
│   │   │           └── service/             # 多个用例共享的业务规则，可选
│   │   ├── ent/                             # 仅供订单服务内部使用
│   │   │   ├── generate.go                  # 手写，定义 go:generate 指令
│   │   │   ├── schema/                      # 手写结构定义，目标结构的唯一来源
│   │   │   ├── client.go                    # 自动生成，禁止手改
│   │   │   └── migrate/                     # 自动生成，禁止手改
│   │   └── migrations/                      # 带版本的表结构变更
│   └── mqueue/cmd/
│       ├── job/                             # mqueue.go、etc/、internal/{config,svc,logic}
│       │   └── jobtype/                     # 任务名、载荷、构造函数
│       └── scheduler/                       # mqueue.go、etc/、internal/{config,svc,logic}
├── pkg/
│   ├── result/                              # HTTP 响应与错误映射
│   ├── log/                                 # logx 字段、脱敏、上下文辅助函数
│   ├── ctxdata/                             # 请求标识等强类型存取
│   ├── middleware/                          # 跨服务 HTTP 中间件
│   └── interceptor/                         # RPC 客户端和服务端拦截器
├── build/Makefile                           # 统一封装 API、RPC、ent 生成与检查命令
├── openspec/                                # 数据库与接口变更说明
├── deploy/                                  # 部署、监控规则
│   └── goctl/                               # 仅用于 HTTP API 的 goctl 自定义模板
├── docs/                                    # 契约、任务清单与处置手册
└── .golangci.yaml
```

### 单进程 REST 与独立 RPC

单一业务域、主要由本服务处理请求、数据和发布周期一致的项目，默认使用单个 go-zero REST 进程。少于 30 个业务 HTTP 接口是典型场景。按实际对外的 HTTP 方法和路由计数，达到 30 个时复核职责和调用关系，数量本身不触发拆分。仅调用其他域已有的 RPC，也可以保留本域的单进程结构。

单进程沿用上图的 `cmd/api/{desc,etc,internal}`。`handler` 绑定请求并调用 `logic`，本域的权限、状态转换和事务在 Logic 或其复用的业务服务内执行，由 `internal/svc/ServiceContext` 注入本域 ent client。新增 HTTP 接口仍从 `.api` 开始，按实际能力生成代码和验收。

已有独立调用方需要稳定的 RPC 契约，或业务域确有独立发布、扩缩容与故障隔离需求时，评估拆出 RPC。比如 12 个接口的计费域已被多个独立服务同步调用，可以有独立 RPC；35 个接口的单域后台也可以维持一个进程。若边界调整会改变数据归属、对外契约或线上兼容性，由负责人在相应 OpenSpec 确认边界和迁移顺序后实施。按上述适用条件选择结构属于常规设计。

### 任务进程与目录选择

新项目按下表选择默认目录，仅启用业务需要的进程。存量项目从已选架构、实际启动入口和注册代码确认角色，沿用同一套目录及契约包。任务吞吐量决定 Worker 的队列和并发配置，计划是否需要在线维护决定调度结构。

| 适用场景 | 进程目录（相对于 `app/mqueue/cmd/`） | 开发入口 |
| --- | --- | --- |
| 仅消费异步或延迟任务 | `job/` 执行任务 | 业务生产者按契约入队，`job/internal/logic/` 注册处理器 |
| 仅需手动触发已知任务 | 复用现有业务 API 和任务执行器 | 业务 API 校验权限与参数后按既有契约入队。需要集中管理多个任务时再设管理入口 |
| 周期计划随代码发布 | `scheduler/` 注册并投递静态计划，`job/` 执行任务 | 新增计划时修改调度器的注册清单，已有任务类型复用原处理器 |
| 周期计划持久化并支持在线增删、启停或调频 | `scheduler/` 提供任务管理 API，`beat/` 同步计划并按时投递，`worker/` 执行任务 | 新增任务类型时扩展 `worker/jobtype/` 并在 `worker/internal/logic/` 注册处理器。已有类型增改计划走管理 API。扩展管理接口时从 `scheduler/desc/*.api` 或其子目录开始，运行项目的 API 生成目标 |

### 依赖方向

```text
单进程请求  HTTP → Handler → 本域 Logic → ent → MySQL
独立 RPC    HTTP → Handler → API Logic → RPC 客户端 → RPC Server → RPC Logic → ent → MySQL
可靠投递    本域 Logic → 同一事务写业务数据与事件 → 投递进程 → Asynq 队列
静态计划    周期调度器（scheduler）→ Asynq 队列
动态计划    管理 API（scheduler）→ 计划存储 → 周期调度器（beat）→ Asynq 队列
手动触发    业务 API 或集中管理 API → Asynq 队列
任务执行    Asynq 队列 → 执行器（job 或 worker）→ 业务用例（跨域调用所属服务契约）→ 业务状态与执行结果
```

- **已拆出本域 RPC 的 API** 负责接入、身份校验、参数校验、跨 RPC 编排和返回值裁剪。RPC 仍需校验资源归属和状态，确保 Job 等其他调用方不能绕过规则。
- **RPC** 负责本域数据和事务。简单用例直接写在 `logic`。多个入口复用规则或状态转换复杂时，在 `service` 中集中实现。业务逻辑通过小接口依赖数据访问能力，由 `internal/svc` 注入具体实现。
- **数据访问** 由本服务的 `internal/svc/ServiceContext` 注入 ent client。单进程 REST 的本域 Logic 可以访问本域 ent。拆出本域 RPC 后，由 RPC Logic 持有该域数据与事务，API 调用 RPC。Handler 始终只调用 Logic。跨域调用方通过数据所有者提供的契约操作数据。

- **任务契约** 放在执行器的 `jobtype/` 下，供生产者、调度器和执行器共同引用。该包只依赖基础类型和必要的序列化、任务库，不引用任一入口的 `internal`、数据库实体或业务客户端。多仓项目将契约发布为有版本的共享模块。
- **公共包** 只收纳稳定的跨域能力，不反向导入 `app/`。业务常量、状态机留在本域。`ServiceContext` 持有进程级共享依赖，每次调用独立创建 Logic，禁止把请求上下文放进全局对象。
