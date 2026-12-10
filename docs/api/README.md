# REST、媒体与 MCP 契约

**状态：设计草案，待批准。** API 对外变更需评估向后兼容，批准后登记契约版本和验收用例。

**已复核的功能差异**。社区邮箱登录 v0.2 已批准；请求链接、预览和确认的接口已按该版本同步。普通登录继续接受仅有 `token` 的确认请求。跨账号切换需要预览返回的 `switchProof`，确认上下文失效时返回 `409 AUTH_CONTEXT_CHANGED`。后台与公共接口沿用原设计。批准记录见 `specs/001-email-auth/review.md`。

OpenAPI 3.1.2（`docs/api/openapi.yaml`） 定义请求字段、状态码、安全方案和响应模型；MCP JSON 工具定义（`docs/api/mcp-tools.json`） 可直接作为 `tools/list` 的工具清单。域名使用设计占位，不需要访问真实站点。 [OpenAPI 规范](https://spec.openapis.org/oas/v3.1.2.html)

| 入口 | 示例路径 | 凭据与字段 |
| --- | --- | --- |
| 公开 REST | `GET /api/v1/public/posts/{postId}` | 始终使用匿名投影，不随 Cookie 变化 |
| 社区 REST | `GET /api/v1/posts/{postId}` | 可选社区会话，按权限返回详情 |
| 社区写入 | `POST /api/v1/posts` | 社区会话，写操作携带对应会话的 `X-CSRF-Token`；发布要求可用昵称 |
| 后台 REST | `POST /api/v1/admin/reports/{reportId}/decision` | 仅后台域名及后台会话，按角色和对象权限审查 |
| MCP | `POST /mcp` | 社区域名，匿名、只读，单独限流 |
| 图片读取 | `GET /api/v1/media/{mediaId}` | 读取时评估引用内容的最新权限和状态 |

## 通用约定

- JSON 字段使用 camelCase。日期按活动时区的 `YYYY-MM-DD`，时间戳使用 RFC 3339。分页默认 20、最多 50，返回 `items` 和 `nextCursor`。游标为不透明值，绑定过滤条件和投影。搜索只根据已校验候选推进游标，不返回原始命中总数。
- 社区与后台分别用 `GET /api/v1/auth/csrf` 和 `GET /api/v1/admin/auth/csrf` 取得会话绑定令牌。邮件、二次验证等无会话写操作校验本站来源。所有变更检查当前资源和权限。用 `expectedVersion` 防止并发覆盖。POST 契约标记 `Idempotency-Key` 的操作在测试环境保留键 24 小时，同主体、操作、键和请求内容返回既有结果，键相同但内容不同报 `409`。重放前仍检查当前权限，安全读取原结果的当前投影。
- 缺失字段与显式 `null` 按契约区分。仅登录可见的帖子或活动返回 `200`、基本字段和 `details: null`；独立请求受限评论返回 `401`。审核隐藏的详情返回 `404`。登录用户受角色或账号状态限制返回 `403`。未发布、已遮盖或不可访问的图片不返回文件。超过额度用 `429`，依赖暂不可用用 `503`，有可估算的等待期时带 `Retry-After`。
- 受限内容改回可读后，收藏和记录按最新状态重新投影。通知中只使用必要摘要，目标路径每次打开仍检查权限。后台操作返回请求 ID，审计对照操作人及目标。
- 上传先创建凭据，再依照返回的 URL、方法和请求头上传，最后确认。正文使用确认返回的站内地址。发帖示例仅为设计数据。

```http
POST /api/v1/posts
Idempotency-Key: example-publish-001
Cookie: __Host-qiong_session=example-session
X-CSRF-Token: example-session-csrf-token
Content-Type: application/json
```

```json
{
  "groupId": "07510744-5dc8-458d-8de0-40285413a4de",
  "title": "低精力的一周，怎么让吃饭简单一点？",
  "markdown": "这周下班回来很累，试了几种准备方式。",
  "visibility": "authenticated",
  "preferences": ["similar_experiences"]
}
```

```json
{
  "type": "https://www.qiong.example/problems/search-unavailable",
  "title": "搜索暂不可用",
  "status": 503,
  "code": "SEARCH_UNAVAILABLE",
  "requestId": "req-example-01"
}
```

## MCP

首版设计锁定协议版 `2026-07-28` 的 Streamable HTTP。实现 `server/discover`、`tools/list`、`tools/call` 与协议要求的基础行为。入口校验请求头与消息元数据，验证受信任的浏览器 Origin，匿名调用无需用户会话。对镜像头不一致返回传输层错误。工具执行错误返回 `isError: true` 和可识别的错误文案，协议错误使用 JSON-RPC error。入口限流独立返回 HTTP `429`。 [MCP Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http) · [工具规范](https://modelcontextprotocol.io/specification/2026-07-28/server/tools)

| 工具 | 共享的公开 REST 查询 |
| --- | --- |
| `list_groups` · `get_group` | `/public/groups` · `/public/groups/{groupId}` |
| `list_posts` · `get_post` | `/public/posts` · `/public/posts/{postId}` |
| `list_post_comments` | `/public/posts/{postId}/comments` |
| `search_posts` | `/public/search/posts` |
| `list_activities` · `get_activity` | `/public/activities` · `/public/activities/{activityId}` |

评论列表缺省返回顶层评论，传入 `parentId` 时返回该评论的直接回复。动态可见性由 Go 业务层判断。工具结果返回符合 `outputSchema` 的 `structuredContent`，另附等价的序列化文本。正文和评论是社区内容，作为数据返回。工具范围不含收藏、历史、个人打卡记录、后台信息或写操作。

```http
POST /mcp
Content-Type: application/json
Accept: application/json, text/event-stream
MCP-Protocol-Version: 2026-07-28
Mcp-Method: tools/call
Mcp-Name: search_posts
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "search_posts",
    "arguments": { "q": "低精力做饭", "limit": 10 },
    "_meta": {
      "io.modelcontextprotocol/protocolVersion": "2026-07-28",
      "io.modelcontextprotocol/clientInfo": { "name": "qiong-contract-example", "version": "0.1.0" },
      "io.modelcontextprotocol/clientCapabilities": {}
    }
  }
}
```
