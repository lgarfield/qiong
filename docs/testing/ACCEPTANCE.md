# 验收矩阵

这些是后续实现的验收用例。文档初始化完成时，核对每个场景的规则、页面、接口和预期结果；上线前再在真实受限环境运行相应测试。测试数据使用合成账号、内容和私有媒体。用例与 PRD 章节及业务规则的映射见 需求追溯（`docs/README.md#需求追溯`）。

## 场景与测试

| 编号 | 场景 | 验收结果 | 依据 |
| --- | --- | --- | --- |
| A01 | 同一邮箱首次注册，两台设备同时确认同一链接 | 一份账户、一次消费。确认的设备获得会话；邮件预览不消费；另一设备和重复请求不登录。 | F1（`docs/domain/FLOWS.md#f1-邮箱注册登录和会话`） · `confirmEmail` |
| A02 | 社区用户或旧角色管理员调用后台 | 社区会话被拒；TOTP 后才能获取后台会话；撤下角色或注销后立即拒绝。 | 权限矩阵（`docs/domain/BUSINESS_RULES.md#判定顺序与访问矩阵`） · `verifyAdminTotp` |
| A03 | 未填昵称尝试发帖或参与打卡 | 已登录用户可先收藏，首次公开参与时提示填写昵称，提交后恢复原动作。 | 账户与帖子原型（`docs/design/PROTOTYPES.md`） · `patchOwnProfile` |
| A04 | 发布图文帖，上传确认被重试，发帖响应超时 | 授权仅适用于原图，失败能重试；同键不重复发布，后台可检查一条索引任务。 | F2（`docs/domain/FLOWS.md#f2-上传发帖回复和可见性`） · `confirmUpload` · `publishPost` |
| A05 | 改为仅登录可见，再以访客或匿名工具读取 | 可见标题、作者、分组与发布时间。无正文、评论、图片和命中摘要。活动关联入口提示登录。 | 权限矩阵（`docs/domain/BUSINESS_RULES.md#判定顺序与访问矩阵`） · `publicGetPost` · `get_post` |
| A06 | 用旧图片地址访问，或用已遮盖词搜索 | 收窄权限后旧地址不能匿名读取；遮盖内容不进入结果，索引版本落后时丢弃候选。 | F2（`docs/domain/FLOWS.md#f2-上传发帖回复和可见性`） · `readMedia` · `publicSearchPosts` |
| A07 | 发帖编辑和首评论并发，评论编辑和直接回复并发 | 按提交顺序只有锁定前的编辑生效；回复后只能追加更正，遮盖保留占位。 | F2（`docs/domain/FLOWS.md#f2-上传发帖回复和可见性`） · `editPost` · `editComment` |
| A08 | 举报并隐藏关联帖 | 举报提交时原帖照常可读。平台隐藏后入口仍在但不可读，活动照常展示。收藏、历史显示不泄露内容的占位。 | F4（`docs/domain/FLOWS.md#f4-举报处置与复核`） · `adminDecideReport` |
| A09 | 重复收藏、历史去重、恢复帖子、主动删除占位 | 收藏唯一、历史时间更新；恢复可见后仍留存的记录重新展示，主动移除的记录保持删除。 | 个人中心原型（`docs/design/PROTOTYPES.md`） · `listBookmarks` · `listHistory` |
| A10 | 晚加入、跨时区、当日和补记并发 | 按活动时区判断，不补加入前日期，同日最多一条；最后一日可在次日结束前补记。 | F3（`docs/domain/FLOWS.md#f3-报名打卡补记与退出`） · `addCheckin` |
| A11 | 退出后再次报名 | 原周期记录仅本人可读，其他参与者只读取新周期中新提交的数据。 | 权限矩阵（`docs/domain/BUSINESS_RULES.md#判定顺序与访问矩阵`） · `leaveActivity` · `readOwnCheckins` |
| A12 | 开场、延期、旧结束任务、静音与平台中止 | 相关参与者收到一次正确通知；延期后旧任务不发结束消息；静音只改变本人帖提醒。 | F3（`docs/domain/FLOWS.md#f3-报名打卡补记与退出`） · `listNotifications` |
| A13 | 限权及复核 | 受限者可登录阅读及管理收藏，不能公开参与。作者收到理由，复核决定入审计。 | F4（`docs/domain/FLOWS.md#f4-举报处置与复核`） · `adminRestrictUser` · `adminDecideFeedback` |
| A14 | 公开 REST 和 MCP 携带真实会话凭据 | 响应与无会话的匿名投影相同，公开详情可读、受限详情不可读，MCP 不提供写操作。 | 接口说明（`docs/api/README.md`） · MCP 工具定义（`docs/api/mcp-tools.json`） |
| A15 | 用户注销并继续从匿名入口读其旧帖子 | 所有会话失效，主页不可读，既有已发布帖子和评论标示「已注销用户」，保持原可见性。 | PRD（`docs/product/PRD.md`） · `closeAccount` |
| A16 | 依赖停止、流量突增、备份恢复 | 独立入口限流，搜索降级，执行器恢复且不重复通知，数据库恢复后权限一致。 | 演练步骤（`docs/operations/RUNBOOK.md#故障演练`） |
| A17 | 首页、分组与搜索使用相同数据样例 | 首页按发布时间倒序，回复不改变顺序；分组和搜索过滤一致；仅公开字段能匿名匹配。 | 首页原型（`docs/design/PROTOTYPES.md`） · `publicListPosts` · `publicSearchPosts` |
| A18 | **首版必过**。用户通过邮箱登录并发帖，另一位登录用户评论 | 作者收到站内通知。从通知回到原帖能看到该评论，回复提交成功并显示在对应讨论中。 | PRD-05、PRD-06（`docs/product/PRD.md`） · `publishPost` · `addComment` · `listNotifications` |
| A19 | **首版必过**。登录用户从讨论帖进入同组打卡、报名并提交记录，随后退出 | 活动接受提交，另一位参与者能查看该记录。退出者仍能读到自己的记录，其他参与者即使刷新活动页也看不到该记录。 | PRD-06（`docs/product/PRD.md#prd-06-打卡与站内通知`） · `communityGetActivity` · `enrollActivity` · `addCheckin` · `leaveActivity` · `readActivityCheckins` · `readOwnCheckins` |

## 执行与交付证据

1. **单元测试**覆盖字段、权限矩阵、日期边界、状态转换和幂等键碰撞。用固定时钟测试跨午夜、延期和补记。
2. **集成测试**用独立 PostgreSQL 和 OpenSearch 实例验证事务、约束、并发、索引延迟和恢复。用可控邮件与对象存储替代服务注入超时。
3. **契约测试**对 REST 请求和响应校验 OpenAPI，对 MCP 工具校验输入和输出 JSON Schema。比较匿名 REST 与 MCP 同场景的投影，并检查越权字段及错误形状。
4. **端到端测试**至少跑 A01、A04、A05、A08、A10、A12 和首版必过的 A18、A19，从社区入口或管理后台完成，同时检查桌面和移动端的空状态、错误状态和登录恢复。
5. **发布评审**附测试版本、结果、失败诊断、请求或追踪 ID、数据库迁移检查、备份和回滚结果。仅文档评审时用静态链接、Mermaid、契约和规则走查作为证据。
