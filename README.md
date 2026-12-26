# 公司 Go 后端开发及 AI 辅助研发标准使用指南

本指南供公司 Go 后端团队开展试点，覆盖新项目、存量服务和异步任务平台。试点基线版本和[适用范围](spec.md#适用范围)以总规范为准。试点团队可直接用现有交付记录参与[试点与发布评估](project-adoption.md#试点与发布评估)。

使用 Codex 开发时，提供**项目名称**和**已确认的业务需求**，从 [Codex 开发入口](spec.md#codex-开发入口) 进入，按任务选择下方分册。

**常用入口**　[总规范与修订记录](spec.md) · [组件版本基线](spec.md#组件版本基线) · [规则冲突与例外](spec.md#规则冲突与例外) · [交付检查](spec.md#交付检查)

[开发工作流](development-workflow.md)说明如何用 OpenSpec 确定交付范围，由 Codex 按 Superpowers 的 TDD、调试和验证流程实施。

## 将规范接入项目

首次使用请先阅读[项目接入与升级](project-adoption.md)。新仓库可用[标准 AGENTS.md 模板](templates/AGENTS.template.md)建立根目录执行入口。已有入口的仓库按[存量差异评估](project-adoption.md#存量差异评估)合并登记项。完成后在目标项目新会话中执行[接入核验](project-adoption.md#接入核验)。

## 给 Codex 的任务模板

将尖括号中的内容替换为实际项目名称、需求正文或仓库内可读取的需求路径。以下示例假设规范位于项目根目录下的 `docs/specs/`。

### 创建新项目

```text
请创建项目 <项目名称>。
已确认的业务需求见 <需求正文或文档路径>。

按 docs/specs/spec.md 和开发工作流整理验收场景，选择最小结构，
完成初始化和业务开发。本地启动后验证成功与拒绝路径，报告交付状态。
```

### 修改存量项目

```text
请在 <项目名称> 中实现 <已确认的需求或 OpenSpec 路径>。

按项目入口和采用的规范，先验证受影响的历史行为，再按 TDD 实施增量。
交付时对照新旧行为列出验证结果及适用的回退方式。
```

### 修复 Bug

```text
请在 <项目名称> 中修复 <复现步骤、实际结果和预期结果>。
从 docs/specs/spec.md 进入，查明现行规格、影响范围及是否需要 OpenSpec 变更。
按系统性调试流程定位根因，用失败测试复现缺陷，再做最小修复。
复测原始输入、邻近边界及受影响调用方，列出实测证据和交付状态。
```

已有项目切换规范版本时，按[升级与回退](project-adoption.md#升级与回退)核对版本差异、迁移安排和验证结果。

## 按开发任务查阅

| 当前任务 | 查阅内容 |
| --- | --- |
| 判断是否需要变更规格，核对生效版本和归档 | [OpenSpec 工作流](openspec-workflow.md) |
| 将验收场景转成测试，保护历史行为 | [TDD 工作流](tdd-workflow.md) · [存量迭代](legacy-project.md) |
| 排查非预期失败，确认能否交付 | [系统性调试](debugging.md) · [完成标准](testing.md#完成标准) |
| 从空目录创建服务，判断是否拆分 RPC | [项目初始化与目录](project-structure.md) · [服务启动与 Makefile](service-lifecycle.md) |
| 新增 HTTP 或 gRPC 接口，调整错误语义、分页 | [接口契约](api-contract.md) · [代码生成](code-generation.md) |
| 新增表、字段、索引，修改查询或迁移历史数据 | [数据库与 ent](database.md) · [代码生成](code-generation.md#ent-生成) |
| 编写业务逻辑、注释，评审权限与数据隔离 | [编码与设计](coding.md) · [安全与审计](security.md) |
| 接入 Redis，处理热点、并发回填和缓存失效 | [连接池与缓存](cache.md) |
| 增加异步任务、手动触发、定时调度或事件订阅 | [任务进程选择](project-structure.md#任务进程与目录选择) · [Asynq 与调度](async-task.md) · [RabbitMQ 与消息契约](messaging.md) |
| 接入通知渠道，处理部分成功和补发 | [共享通知](notification.md) |
| 接入日志、Metrics、告警，验证容量和故障恢复 | [可观测性](observability.md) · [性能与恢复](performance.md) |
| 提交评审、升级组件或变更部署组合 | [本地测试](testing.md) · [运行时兼容性验收](runtime-compatibility.md) |

## 何时需要人工裁定

仅在业务待决、架构例外或兼容性风险缺少有效决定时，按[自主实施与人工裁定](spec.md#自主实施与人工裁定)汇总影响与选项。沿用项目既有审批要求，继续独立工作。

## 本地运行与交付

以下命令适用于采用[参考 Makefile](service-lifecycle.md#makefile-参考) 的新项目。在业务项目根目录执行，按已启用能力选择目标。存量项目使用仓库约定的等价命令。

| 操作 | 参考命令 |
| --- | --- |
| 查看项目支持的目标 | `make -C build help` |
| 重新生成变更涉及的代码 | `make -C build api`、`make -C build rpc` 或 `make -C build ent` |
| 构建并使用本地配置启动 API | `make -C build run SERVICE=api` |
| 运行 vet、lint 和模块测试 | `make -C build check` |
| 在隔离依赖就绪后执行集成测试 | `make -C build test-integration` |

启动后从实际入口核对响应和业务结果。示例中的 `check` 只运行表中三项，生成、格式、竞态与集成测试按[交付检查](spec.md#交付检查)另行执行。按[完成标准](testing.md#完成标准)报告实际状态。
