# 本地工程基座 T00

**确认日期**：2026-12-10。本文记录目录、工程选型、启动方式和验收。T00 与业务任务的关系见 `specs/001-email-auth/tasks.md`。产品范围和架构沿用已批准的 PRD、ADR 与邮箱登录设计。

## Git 基线

初始文档基线为 `f364a2b`。2026-12-14 已将 `chore/bootstrap-local-dev`、`feat/email-auth-storage`、`feat/email-auth-request` 和 `feat/email-auth-delivery` 的提交快进汇入 `main`。本次代码基线是 `78202eb`，包含 T00 工程基座、T01 认证存储、T02 链接申请和 T03 邮件执行器。`origin` 为 `https://github.com/lgarfield/qiong.git`。

换机从 `main` 接续。T01 数据库用例和 T02 HTTP 请求已有本机通过记录。T03 仍待真实 Mailpit 收件和故障恢复验收，T04 尚未开始。启动本地工程后，使用本页「本地验证邮件投递」步骤复跑。该基线用于开发接续。

日常工作使用 `git status --short --branch` 核对上下文，用独立分支或工作树分隔任务。同次交付核对 `git diff --check` 与 `git diff --cached --check`。项目宪章见 `.specify/memory/constitution.md`。

## 目录和选型

| 位置 | 职责 |
| --- | --- |
| `apps/web/`、`apps/admin/` | 社区与管理后台各自拥有 Next.js 应用和独立构建入口。T00 先搭建社区入口；后台目录随首次后台交付创建。 |
| `cmd/api/`、`cmd/worker/` | Go API 与执行器的独立进程入口，使用同一个根模块 `github.com/lgarfield/qiong`。 |
| `internal/`、`db/migrations/` | Go 业务包、基础适配层以及版本化数据库迁移。第一个业务迁移由 T01 交付。 |
| `compose.yaml`、`.env.example` | 本地依赖容器和公开配置模板。真实本机环境文件为 `.env.local`。 |
| `docs/`、`specs/` | 项目级规范、运行手册与各功能的设计及验收。 |

| 组件 | T00 采用 |
| --- | --- |
| Web | Node.js 26.15.0 LTS，采用所附 npm 11.21.3。根目录使用 npm workspaces 和单个 `package-lock.json`。社区采用 Next.js 16.5.1、App Router、React 19.3.1 和 TypeScript，首次安装后将依赖锁文件纳入版本控制。 [Node.js 发布说明](https://nodejs.org/en/blog/release/v26.15.0/) · [Node.js 下载归档](https://nodejs.org/en/download/archive/v26.15.0) · [Next.js 支持策略](https://nextjs.org/support-policy) |
| Go | 采用 Go 1.26.12，包含较当前已安装的 1.26.4 更新的修复。T00 的 HTTP 健康检查先用标准库。数据库驱动随 T01 的迁移和身份存储选型。 [Go 发布历史](https://go.dev/doc/devel/release) |
| 数据库 | 本地使用 `postgres:18.7-bookworm`，命名卷挂载 `/var/lib/postgresql`。PostgreSQL 容器端口为 5432，本机默认端口 55432。 [PostgreSQL 官方镜像](https://hub.docker.com/_/postgres) |
| 测试邮件 | 使用 `axllent/mailpit:v1.34.1`。本机 SMTP 默认 11025，收件箱默认 18025；Compose 内部分别使用 1025 和 8025。 [Mailpit 发布记录](https://github.com/axllent/mailpit/releases) · [Mailpit 镜像与端口](https://mailpit.axllent.org/docs/install/docker/) |

T00 本地依赖仅包括 PostgreSQL 和测试邮件。OpenSearch、对象存储和观测组件沿用各自 ADR，随需要它们的任务接入。Web 在本机默认 3000，Go API 默认 8080，执行器独立启动并在 8081 提供健康接口。三个健康接口只检查各自的进程。邮箱认证的浏览器验证使用其设计规定的域名、Cookie 和 HTTPS。

## 启动本地依赖

`.env.example` 可以提交，`.env.local` 由 Git 忽略。首次复制后，为 `QIONG_POSTGRES_PASSWORD` 填写本地测试密码。端口冲突时修改对应的配置项。多工作树并行时为每个工作树使用不同 Compose 项目名、端口和本地配置。

```sh
cp -n .env.example .env.local
# 编辑 .env.local，填入本地测试密码
docker info
docker-compose --env-file .env.local config --quiet
docker-compose --env-file .env.local up -d --wait
docker-compose --env-file .env.local ps
docker-compose --env-file .env.local exec -T postgres pg_isready -U qiong -d qiong
curl --fail --silent --show-error http://127.0.0.1:18025/readyz
```

上面两个探针使用示例账号、库名和端口，修改配置时同步修改探针。SMTP smoke 使用本地地址发送一封合成测试邮件，在收件箱确认收到。停止依赖使用 `docker-compose --env-file .env.local down`，保留数据库卷。 [Mailpit 健康检查](https://mailpit.axllent.org/docs/integration/healthcheck/)

## 启动应用基座

安装上表指定的工具链后，在仓库根目录执行：

```sh
npm install
npm run typecheck:web
npm run build:web
make check-go
make dev
```

已有锁文件时用 `npm ci` 安装依赖。`make dev` 构建两个 Go 进程、启动本地依赖，并运行 Web、API 和执行器。按 Ctrl-C 停止应用进程。容器可继续为再次启动提供依赖，使用 `make deps-down` 停止容器并保留数据库卷。并行工作树可用 `QIONG_WEB_PORT`、`QIONG_API_ADDR` 和 `QIONG_WORKER_ADDR` 覆盖相应应用端口。

另开终端检查应用健康：

```sh
curl --fail --silent --show-error http://127.0.0.1:3000/healthz
curl --fail --silent --show-error http://127.0.0.1:8080/healthz
curl --fail --silent --show-error http://127.0.0.1:8081/healthz
```

## 验收进度

2026-12-11，用户确认已在本机执行并完成运行验证。下表分别记录本机确认和当前会话实际复核的部分。

| 检查 | 当前结果 |
| --- | --- |
| 本地 Git 与分支 | 已验证文档基线、独立分支、暂存和 Git 对象完整性。 |
| 现有工具 | 当前会话默认 `go version` 为 1.26.12。当前会话的 Node 和 npm 分别为 26.13.1 和 11.20.0，低于项目目标版本，不能以该会话的结果替代目标版本验证。 |
| 本地依赖配置 | Compose、端口、卷和启动脚本的静态验证通过。`.env.local` 已生成并核对为忽略文件。 |
| 容器及服务连通 | 本机实跑由用户确认。当前会话无法访问 Colima socket，重试本地 HTTP 探针没有连接到运行实例，本会话未独立复核数据库和邮件送达。 |
| Go API 与执行器 | 当前会话用目标 Go 1.26.12 运行健康处理器测试、编译 API 和执行器，均通过。进程 HTTP 实跑结果来源为用户的本机确认。 |
| 社区 Web | 锁文件已生成，`npm ls --workspace @qiong/web --depth=0` 确认依赖已安装，`tsc --project apps/web/tsconfig.json --noEmit --incremental false` 通过。当前会话未重新执行 Web 构建。 |
| T00 交接 | 工程基座保留 `package-lock.json` 和本机启动验证结果。T01 存储设计批准后从该基座创建独立分支。 |

修改范围包括工具版本或模块拓扑时，先核对相应 ADR。合成测试数据和构建产物沿用 `.gitignore` 中的本机边界。

## 邮箱认证迁移与数据库验证

使用 Go 1.26.12 和 PostgreSQL 18。运行 `make install-goose` 将固定版本的 Goose 安装到 `.local/bin/goose`。复跑迁移和集成测试可使用本地 Compose 的 PostgreSQL。测试连接的账号需能创建临时数据库。

```sh
make deps-up
make install-goose
.local/bin/goose -env=none -dir db/migrations validate
make check-auth-storage
```

`make check-auth-storage` 默认读取 Compose 解析后的 `.env.local` 配置，使用 PostgreSQL 在本机回环地址发布的端口，并对连接 URL 中的凭据自动编码。使用独立的 PostgreSQL 测试实例时，可以用 `QIONG_AUTH_TEST_DATABASE_URL` 显式覆盖，例如 `postgres://qiong:<本地密码>@127.0.0.1:55432/postgres?sslmode=disable`。覆盖地址中的 URL 保留字符需自行编码。

测试会创建并清理名称以 `qiong_t01_` 开头的两个随机数据库，覆盖空库、预置合成数据的库、重复迁移、锁竞争和事务回滚。普通 `make check-go` 仅在显式提供测试连接地址时运行数据库用例。

本地应用库要应用迁移时，单独设置 `QIONG_MIGRATION_DATABASE_URL`，并运行 `make migrate-up`。迁移由单独的发布任务运行。首份迁移的 `down` 保留数据并拒绝降级。应用回滚使用兼容的上一版本，数据库恢复按 `docs/operations/RUNBOOK.md` 的备份与发布关卡处理。

## 本地验证邮箱链接申请

用 Ctrl-C 停止已运行的 `make dev`，再执行 `make dev`。默认从 `.env.local` 对应的 Compose 配置读取应用库和回环端口，复用 `.local/auth-key`，在启动 API 前应用本地迁移。该密钥首次启动时生成，供后续启动和邮件执行器使用。保留现有密钥以继续读取已写入的邮箱数据和待办。

API 启动日志出现 `community email request enabled` 后，可以发起下方请求。

直接启动 API 或使用自定义数据库时，可通过以下变量配置。显式提供数据库 URL 时，由调用方先为目标库运行迁移。数据库 URL 中的凭据保留字符需要编码。

| 变量 | 本地设置 |
| --- | --- |
| `QIONG_AUTH_DATABASE_URL` | 使用应用库的连接地址。例如 `postgres://qiong:<本地密码>@127.0.0.1:55432/qiong?sslmode=disable`。直接运行 API 二进制且未设置此变量时，仅提供健康检查。 |
| `QIONG_AUTH_KEY` | 本地生成一次 32 字节随机密钥并安全保存，例如使用 `openssl rand -hex 32`。重启使用同一密钥，因为邮箱查找键和待办加密均依赖它。 |
| `QIONG_COMMUNITY_ORIGIN` | 社区地址。`make dev` 默认使用 `http://127.0.0.1:3000`，随 `QIONG_WEB_PORT` 调整。 |
| `QIONG_AUTH_SOURCE_PER_HOUR` | 每来源每小时的请求额度。`make dev` 默认使用 `20`，部署配置独立确定。 |
| `QIONG_AUTH_RETURN_PATHS` | 可选，逗号分隔的已允许社区路径。默认允许 `/`。 |
| `QIONG_AUTH_TRUSTED_PROXIES` | 直连时留空。使用反向代理时按部署配置列出可信网段，代理须提供实际连接来源。 |

```sh
curl -i http://127.0.0.1:8080/api/v1/auth/email/request \
  -H 'Origin: http://127.0.0.1:3000' \
  -H 'Content-Type: application/json' \
  --data '{"email":"tester@example.test","returnTo":"/"}'
```

新请求应得到无正文的 `202`。一分钟内重试同一邮箱应得到 `429` 和 `Retry-After`。在独立测试库中用 `make check-auth-storage` 验证并发额度与数据一致性。

## 本地验证邮件投递

使用默认 Compose 的 `make dev` 会给执行器设置本地数据库和 Mailpit SMTP 端口。直接运行执行器时，设置 `QIONG_WORKER_DATABASE_URL`、与 API 相同的 `QIONG_AUTH_KEY`、`QIONG_COMMUNITY_ORIGIN` 和 `QIONG_MAILPIT_SMTP_ADDR`。Mailpit SMTP 默认为 `127.0.0.1:11025`，适配器只接受回环地址。

1. 启动并保持 `make dev` 运行，确认日志有 `community email delivery enabled`。如果日志显示投递已禁用，检查执行器环境。使用自定义 API 数据库地址时，启动流程要求另行配置执行器数据库和 SMTP。
2. 在另一终端运行 `make check-auth-delivery`。命令检查 API 和执行器，向每次生成的合成邮箱申请链接，再到 Mailpit 核对收件及链接片段。成功后也可在 Mailpit 收件箱中查看这封测试邮件，默认地址为 `http://127.0.0.1:18025`。社区确认页面由 T06 交付。
3. `make check-auth-storage` 单独验证 PostgreSQL 约束、并发领取、租约过期重领、失效批次拦截和密文清理。它使用隔离测试库，不投递邮件。

本地故障演练可用 `docker-compose --env-file .env.local stop mailpit` 暂停收件服务。提交一个新的合成邮箱请求，观察执行器记录 `outcome=retry`，再用 `docker-compose --env-file .env.local up -d mailpit` 恢复并确认收件。日志只记录事件 UUID、尝试次数和结果。

换机后为新测试环境从 `.env.example` 建立 `.env.local`，安装工具链及 Web 依赖，再运行 `make dev`。新测试数据库可以生成新的本机密钥。若保留旧测试库及其待办，需要通过安全渠道迁移与该库对应的 `.local/auth-key`。
