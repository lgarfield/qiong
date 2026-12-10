# 「穷」项目文档

这里是需求、设计和验收的导航。先阅读 Repository Guidelines（`AGENTS.md`），再按本次需求查看对应的规格。PRD V1.0（`docs/product/PRD.md`）已于 2026-12-10 获产品负责人批准，作为首版产品基线。A18、A19 为首版必过验收。

| 阅读顺序 | 交付物 | 用途 |
| --- | --- | --- |
| 1 | PRD V1.0（`docs/product/PRD.md`） | 产品定位、首版范围和后续版本 |
| 2 | 业务规则（`docs/domain/BUSINESS_RULES.md`） | 规则编号、可见性和访问矩阵 |
| 3 | 全局架构（`docs/architecture/README.md`） · ADR（`docs/architecture/adr/README.md`） | 部署、模块与既有架构决策 |
| 4 | 数据模型（`docs/domain/DATA_MODEL.md`） · 业务流程（`docs/domain/FLOWS.md`） | 数据、状态、事务与关键流程 |
| 5 | 接口说明（`docs/api/README.md`） · OpenAPI（`docs/api/openapi.yaml`） · MCP 工具定义（`docs/api/mcp-tools.json`） | 设计草案，供契约评审 |
| 6 | 低保真原型（`docs/design/PROTOTYPES.md`） · 验收矩阵（`docs/testing/ACCEPTANCE.md`） | 页面交互与可验证场景 |
| 7 | Harness 手册（`docs/engineering/HARNESS.md`） · 运行手册（`docs/operations/RUNBOOK.md`） | 阶段关卡、并行交接、迁移、故障演练与发布 |
| 参考 | 后续产品规格（`docs/product/ROADMAP.md`） · 术语表（`docs/GLOSSARY.md`） | 演进边界与术语 |

项目宪章初稿见 `.specify/memory/constitution.md`。Git 引导、工具版本与可运行性检查见 `docs/engineering/LOCAL_DEVELOPMENT.md`。邮箱登录设计及社区 API 差异已批准，其余契约保留草案状态。当前尚无可执行数据库 Schema 或 Migration。发现规则、契约、数据或验收冲突时，记录出处与影响，由产品负责人裁决；批准后同步原有对应文档。

**当前功能**。社区邮箱注册、登录与会话（L3）。需求见 `specs/001-email-auth/spec.md`，已批准方案见 `specs/001-email-auth/plan.md`，批准与分析见 `specs/001-email-auth/review.md`，实施任务见 `specs/001-email-auth/tasks.md`。

## 需求追溯

| PRD 章节 | 业务规则 | 验收编号（`docs/testing/ACCEPTANCE.md#场景与测试`） |
| --- | --- | --- |
| PRD-03 账户与个人资料（`docs/product/PRD.md#prd-03-账户与个人资料`） | BR-01 | A01、A03、A15 |
| PRD-04 分组、发现与个人找回（`docs/product/PRD.md#prd-04-分组发现与个人找回`） | BR-02、BR-06 | A06、A09、A16、A17 |
| PRD-05 发帖、交流与可见性（`docs/product/PRD.md#prd-05-发帖交流与可见性`） | BR-03、BR-04 | A04、A05、A06、A07、A08、A14、A18 |
| PRD-06 打卡与站内通知（`docs/product/PRD.md#prd-06-打卡与站内通知`） | BR-04、BR-05、BR-06 | A08、A10、A11、A12、A18、A19 |
| PRD-07 治理、公开接口与运营验收（`docs/product/PRD.md#prd-07-治理公开接口与运营验收`） | BR-07、BR-08 | A02、A08、A13、A14、A16 |
