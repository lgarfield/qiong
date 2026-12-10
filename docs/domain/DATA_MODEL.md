# 数据模型设计

## 实体与约束

| 实体 | 核心字段和约束 |
| --- | --- |
| User / Identity / Session | 用户 UUID、可空昵称和头像、公开帖子开关、账号状态。登录身份按渠道和渠道 subject 唯一，已核验邮箱独立唯一。会话存凭据摘要、用途、过期及撤销时间，社区与后台用途互斥。 |
| EmailLoginBatch | 社区邮箱查找键与用途唯一，保存当前签发批次，作为链接签发、确认和注销撤销的串行点。 |
| LoginChallenge | 凭据摘要、目标身份、用途、站内返回路径、有效期、消费时间。社区挑战关联签发批次。一次成功确认最多建立一个会话，原批次余下未用链接失效。 |
| Group | UUID、唯一 slug、名称、简介、展示状态。首版由平台维护。 |
| Post / Addition / Comment | Post 有归属、作者、标题、Markdown、可见性、审核状态、发布日期、内容版本。Addition 追加时间和正文。Comment 有归属帖和可空的直接父评论，父评论必须同帖。遮盖按内容版本校验。 |
| Media | UUID、上传者、所属内容、对象键、内容类型、字节数、校验摘要和状态。一次上传只能绑定一份内容，公开 Markdown 使用平台媒体路径。 |
| Activity | UUID、分组、可选的同组帖子、发起人、标题、说明、目标、类型、可见性、时区、开始日、结束日和状态。 |
| Enrollment / Checkin | 参与记录包含加入和退出时刻。每次重新加入建一个参与周期。同活动同用户同日期最多一条记录，保留来源参与周期、提交时间和可空备注。 |
| Like / Bookmark / Reading | 按用户和帖子唯一。Reading 保存最近一次成功读取正文的时间。占位只公开记录标识和不可访问状态。 |
| Notification / ThreadMute | 通知按收件人和业务事件唯一，收件人标记已读。帖子静音按用户与帖子唯一。 |
| Report / Feedback / Restriction / Audit | 举报和反馈保存提交人、目标、原因、状态。限制有起止时间和原因。审核及管理动作记录操作者、目标、结果和审计时间。 |
| Outbox / Idempotency | 待办保存事件标识、业务键、到期时间、重试次数和租约。幂等键绑定主体、操作和请求摘要。 |

持久记录按 模块边界（`docs/architecture/README.md#组件与部署`）指定维护者。用户私有资料、收藏、历史和通知以用户为所有者。帖子、活动及其附属数据用所属资源和操作者共同判定权限；待办、幂等记录及审计由对应模块管理。设计评审时核对每项数据的所有权、唯一性及跨模块一致性。

日期按活动的 IANA 时区计算，时间戳用 UTC。稳定分页按排序值和 UUID 共同确定顺序。服务端生成作者、时间、版本、状态和审计数据。

```mermaid
erDiagram
    USER ||--o{ IDENTITY : owns
    USER ||--o{ SESSION : owns
    GROUP ||--o{ POST : contains
    GROUP ||--o{ ACTIVITY : contains
    POST o|--o{ ACTIVITY : links
    POST ||--o{ COMMENT : contains
    POST ||--o{ ADDITION : contains
    ACTIVITY ||--o{ ENROLLMENT : records
    USER ||--o{ ENROLLMENT : joins
    ENROLLMENT ||--o{ CHECKIN : records
    POST ||--o{ BOOKMARK : saved
```

## 权限规则引用

读取字段、写操作和各类身份的权限统一见业务规则与访问矩阵（`docs/domain/BUSINESS_RULES.md#判定顺序与访问矩阵`）。本文的字段、关系和约束用于技术设计。实际数据结构以批准后的数据库 Schema 和版本化 Migration 为准。

## 状态与派生数据

```mermaid
stateDiagram-v2
    [*] --> Scheduled
    Scheduled --> Active: Start
    Scheduled --> Cancelled: Creator cancels
    Active --> Grace: Scheduled end
    Active --> Interrupted: Platform stops
    Grace --> Closed: Backfill closes
    Cancelled --> [*]
    Interrupted --> [*]
    Closed --> [*]
```

- 开始日零点进入 Active；结束日次日零点进入 Grace；Grace 再经过一个当地日进入 Closed。报名和打卡按时间即时判定，任务执行器负责通知和补偿，不决定操作是否合法。活动延期在同一事务更新截止时间和版本，失效的旧提醒任务不发通知。
- 评论首次收到其他人回应的锁定时间存为不可逆的业务事实。隐藏或恢复该回应不重新解锁。编辑、锁定和遮盖按版本及事务同步；遮盖写回可读版本，旧内容不进入正文、索引、缓存、通知或匿名返回。
- 旧读取记录恢复展示时重新投影当前数据。活动公开描述不复制关联帖正文。派生索引和通知不得反向成为权限来源。
- 首版角色为社区用户、审核员和管理员。审核员处理举报、内容和复核；管理员额外管理分组、账号限制与后台角色。社区账号角色不自动建立后台会话。
