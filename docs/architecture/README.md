# 系统架构与决策记录

## 组件与部署

```mermaid
flowchart LR
    Visitor["访客与社区用户"] --> Edge["反向代理"]
    Operator["平台运营"] --> Edge
    Client["REST 与 MCP 调用者"] --> Edge
    Edge --> Web["社区 Next.js SSR"]
    Edge --> Admin["管理 Next.js SSR"]
    Edge --> API["Go API 与 MCP"]
    Web --> API
    Admin --> API
    API --> DB[("PostgreSQL")]
    API --> Search[("OpenSearch")]
    API --> Media[("私有对象存储")]
    Visitor -->|短期上传授权| Media
    Worker["独立 Go 执行器"] --> DB
    Worker --> Search
    Worker --> Email["邮件供应商"]
    Worker --> Media
    Web --> Collector["OpenTelemetry Collector"]
    Admin --> Collector
    API --> Collector
    Worker --> Collector
    Collector --> Tempo["Tempo"]
    Collector --> Prom["Prometheus 指标"]
    Tempo --> Grafana["Grafana"]
    Prom --> Grafana
```

同仓规划社区 Web、管理后台和 Go 服务各自的构建产物，Go API 与任务执行器共享领域包，分别启动和部署。社区和后台使用独立域名及 host-only Cookie，反向代理按域名及路径限制到达的服务。数据库、搜索和观测端口仅供内部网络。对象存储和邮件为外部依赖，本地用可控的测试替代。首个受限环境在单台主机运行各容器。 邮件、对象存储、搜索及未来第三方登录通过各自的适配层接入，业务模块依赖项目内接口，供应商配置与凭据由部署环境提供。

| 后端边界 | 拥有的数据及职责 | 交互 |
| --- | --- | --- |
| 账户 | 身份、社区与后台会话、TOTP 和账户状态 | 为其他模块提供请求主体，限制由治理发起 |
| 社区 | 分组、帖子、评论、媒体和搜索投影 | 返回带权限的内容，发布内容版本更新事件 |
| 活动 | 活动、参与周期及个人进度 | 校验同组关联，发布生命周期事件 |
| 互动与通知 | 点赞、收藏、历史、静音、订阅与站内通知 | 检查社区和活动权限，消费评论、回复与活动事件 |
| 治理 | 举报、反馈、审核动作和审计 | 调用目标模块执行隐藏或限权，同事务保存审计 |
| 对外入口 | REST、管理 API、MCP、媒体访问 | 组合上述能力并选择字段投影 |

Web 服务端渲染也通过 Go 读取数据。带会话的响应与受保护媒体使用私有、不可共享的缓存策略。首版对包含动态可见性的正文、图片和搜索结果使用 `Cache-Control: no-store`。公开 REST 与 MCP 使用同一匿名查询能力，响应由专用 DTO 白名单构建。

OpenSearch 为内部派生服务。公开索引只存公开投影，对正常公开帖索引正文，对受限帖只索引公开字段。登录查询可检索第二份投影。Go 只接收候选 ID 与内容版本，批量校验 PostgreSQL 当前状态和版本后才返回结果。丢弃过时命中，不直接透出引擎的摘要、总数和聚合。执行器对每个更新携带的内容版本去重，旧任务不能覆盖新状态；遮盖或隐藏后重建或移除旧文档。索引可由 PostgreSQL 全量重建，切换前比较样本、版本和权限。用同一组简中样例对比 CJK 与 ICU，再记录分析器与索引映射；首轮基准使用内置 CJK。 [CJK 分析器](https://docs.opensearch.org/latest/analyzers/language-analyzers/cjk/) · [ICU 分析器](https://docs.opensearch.org/latest/analyzers/language-analyzers/icu/)

业务事务写入待办，执行器按可用时间和租约领取，失败按 运行手册（`docs/operations/RUNBOOK.md`） 重试。通知去重键由事件和收件人组成，索引以内容版本防止乱序。邮件采用供应商支持的幂等机制；供应商无法确认是否接受时，可能重复投递同一条一次性链接，链接仍仅能成功使用一次。受限环境日志保留追踪 ID，服务端链路经 Collector 发送到 Tempo，指标由 Prometheus 采集并在 Grafana 展示。邮件凭据、Cookie、令牌、草稿和正文不进入观测字段。 [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/) · [Grafana Tempo](https://grafana.com/docs/tempo/latest/)

## 架构决策

ADR-01 至 ADR-07（`docs/architecture/adr/README.md`）记录决策、理由和重评条件。功能 Spec 引用相关 ADR 编号，变更时以审批结论更新记录。
