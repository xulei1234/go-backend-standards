# 契约与生成工具

[开发入口与版本](spec.md) · [交付检查](spec.md#交付检查)

从[总规范](spec.md#组件版本基线)取版本。使用项目锁定补丁。首次初始化优先采用公司已验证的补丁，缺少项目锁定时在指定版本线内解析可用稳定补丁并立即固定。按启用能力将依赖写入 `go.mod`，记录生成器完整版本、构建用 Go 和参数。通过 `go version -m <工具路径>` 校验 Go 工具，通过 `protoc --version` 校验编译器。多版本共存时优先使用项目工具目录。

HTTP 选入 `github.com/zeromicro/go-zero`，RPC 选入 `google.golang.org/grpc` 和 `google.golang.org/protobuf`，ent 选入 `entgo.io/ent`。首次用 `go get 模块@完整补丁` 选入依赖，再执行 `go mod download`，独立安装生成器。按[TDD 的生成边界](tdd-workflow.md#代码生成边界)安排测试、修改源定义和生成。引用生成类型后运行 `go mod tidy`，复核模块差异并编译。启用 vendor 时按项目流程同步。工具缺失先查缓存、锁文件和已批准的模块代理。

## 代码生成与契约一致性

HTTP 接口以 `.api` 为唯一契约来源，由 goctl 生成 API 代码。RPC 接口以 `.proto` 为唯一契约来源，直接使用 `protoc`、`protoc-gen-go` 和 `protoc-gen-go-grpc` 生成消息与服务绑定。使用 ent 作为 ORM，按[变更流程](database.md#变更流程)从 `ent/schema/*.go` 生成数据访问代码。

| 规范 | 级别 | 验收要求 |
| --- | --- | --- |
| 统一生成入口 | 必须 | 新项目由 `build/Makefile` 封装已启用的生成任务。存量可沿用已登记、能复现相同产物的等价命令。两者均锁定工具、插件、参数及输出路径 |
| HTTP 模板 | 必须 | goctl 仅负责 HTTP API。模板纳入版本管理，生成命令显式指定仓库内的模板目录，禁止依赖个人模板 |
| RPC 独立生成 | 必须 | RPC 目标直接调用 protoc 和两个官方 Go 插件，禁止调用 `goctl rpc` 或使用 `--zrpc_out`。首次启用、生成链路变更或原验证失效时，在无 goctl 的环境验证业务协议及适用的探针可独立生成 |

**Protobuf 契约。** 明确 proto 包名、服务名和 `go_package` 的 Go 导入路径。按业务操作定义请求和响应，只复用语义一致的消息。用 `optional`、`oneof` 和明确的消息类型表达存在性或互斥关系。禁止用通用 `bytes result_json`、JSON 字符串或无约束字段集合承载常规业务对象。二进制内容可用 `bytes`，需规定大小和传输方式。HTTP 路径、响应包装和状态码映射由 API 层负责。

已发布字段不得复用编号或随意改变类型与含义，删除时保留原编号和名称为 `reserved`。变更服务名、完整方法名或流式调用方式时，须评审兼容性，同步更新调用方、方法授权清单与回退方案。

## HTTP 生成

首次在项目根目录执行 `goctl template init --home deploy/goctl`，纳入版本管理的是实际使用的 `api/` 模板。命令会覆盖模板，已有模板时在临时目录初始化并比较后合入。模板变更验证所有使用方。每个 API 一个入口 `desc/<域>.api`，按业务拆分时从根文件 import，相同前缀及中间件按组定义，方法与路径组合及 handler 名称在服务内唯一。

下例为 `app/order/cmd/api/desc/order.api`，只演示未分页的订单标识列表。真实契约以已批准需求为准。

```text
syntax = "v1"

type OrderResp {
    Code int `json:"code"`
    Msg string `json:"msg"`
    Data []string `json:"data"`
}

@server (
    prefix: /api/v1
)
service order-api {
    @handler ListOrders
    get /orders returns (OrderResp)
}
```

使用[构建目标](service-lifecycle.md#makefile-参考)执行 `make -C build api`。`--style go_zero` 固定文件风格。首次生成后核对入口、路由、types、handler、logic、配置名及样例。按[响应出口](api-contract.md#响应出口)配置一次统一写回。上述类型已经包含外层响应字段，写回时直接序列化，避免二次嵌套。业务逻辑返回领域结果，适配层转换为契约类型。

## 原生 RPC 生成

每个服务独立维护 `pb/`；不兼容版本并存时按 `pb/v1/`、`pb/v2/` 分目录并使用不同的导入路径。共享消息从所有者发布的版本化契约引入，固定导入根和版本，每个文件仅生成一次。`go_package` 与实际 Go 模块及输出目录一致。以下为 `app/order/cmd/rpc/pb/order.proto`。

```proto
syntax = "proto3";
package order.v1;
option go_package = "example.com/orders/app/order/cmd/rpc/pb;pb";

message ListOrdersRequest {}
message ListOrdersResponse { repeated string ids = 1; }
service Order {
  rpc ListOrders(ListOrdersRequest) returns (ListOrdersResponse);
}
```

以下示例从目录示例中的 `app/order/cmd/rpc` 执行，假设 `pb/order.proto` 的 `go_package` 指向该模块的 `pb` 包。项目通过生成入口固定工作目录、导入根与输出策略。

```sh
protoc -I . \
  --go_out=. --go_opt=paths=source_relative \
  --go-grpc_out=. --go-grpc_opt=paths=source_relative \
  pb/order.proto
```

## ent 生成

新项目先将 `entgo.io/ent` 加入模块。工具安装使用项目 Go 工具链执行 `go install entgo.io/ent/cmd/ent@<同一补丁>`。检查 PATH 中实际命中的生成器。若出现 `package requires newer Go version`，先核对生成器的编译工具链，使用项目 Go 重建同版工具。已有工具锁定方案时沿用。

在 `app/order/ent/generate.go` 放置以下指令。默认只选需要的功能，用到原子 upsert 或查询修改器时在该指令中分别增加 `--feature sql/upsert` 或 `--feature sql/modifier`，复核生成 API 及调用方。

```go
package ent

//go:generate ent generate ./schema
```

首次定义 `app/order/ent/schema/order.go` 的最小字段示例如下。新实体按 Go 类型命名，文件名用小写下划线。示例仅验证生成，项目从首张表开始按[数据库规则](database.md)核对真实表名、UTC 写入、批量更新、时间精度和删除过滤，多表复用公共 mixin。

```go
package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// Order 定义订单表的基础字段。
type Order struct {
	ent.Schema
}

// Fields 指定主键、时间和逻辑删除标记。
func (Order) Fields() []ent.Field {
	return []ent.Field{
		field.Int64("id"),
		field.Time("created_at").Default(time.Now).Immutable(),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now),
		field.Bool("deleted").Default(false),
	}
}
```

使用 `make -C build ent` 生成 Go 文件，按[迁移与回滚](database.md#迁移与回滚)另行生成、检查和回放 DDL。

## 重复生成与保护

先修改契约、schema 或模板，再重新生成并在同一次变更中提交源文件和对应产物。禁止手改受管路由、HTTP 类型、`*.pb.go`、`*_grpc.pb.go`、ent 生成文件和所有标有 `DO NOT EDIT` 的文件。RPC 服务实现、拦截器、配置、依赖装配及业务 Logic 由开发者按职责维护。

契约、schema、共享模板或生成配置发生变化时，提交评审前须在包含本次变更的干净本地副本中通过项目入口重新生成，覆盖受影响服务。重新生成须成功，受管产物与待评审版本一致，新增产物均已纳入版本管理。

首次生成后将无生成保护标识的入口、配置、Handler、Logic、ServiceContext 视为手写维护区。再次生成前保存工作区基线，在隔离副本中运行相同目标，对照新增、覆盖、失效文件和未跟踪产物。生成器跳过已有文件时，按新签名调整适配层。旧路由或生成类型有调用方时按契约迁移。连续生成两次，第二次的受管文件集合、内容及手写区均应无意外差异。
