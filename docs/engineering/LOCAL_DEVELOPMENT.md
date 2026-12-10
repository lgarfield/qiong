# 本地工程初始化与环境检查

**检查日期**：2026-12-10。工作区为 macOS arm64。登录任务的 T00 进度见 `specs/001-email-auth/tasks.md`。

## Git 基线

GitHub 仓库为 `https://github.com/lgarfield/qiong.git`，公开，默认分支为 `main`。GitHub 连接器在初始化检查时确认远端为空。本地 Git 为 Apple Git 2.39.5，可解析提交者身份。

本机终端已初始化工作区。复查确认当前在 `main`，`origin` 的读取和推送地址均为上述 URL。检查时本地尚无首个提交。当前执行环境运行 `git add` 时无法创建 `.git/index.lock`，暂存、提交和创建分支均未完成。命令行的 `git ls-remote` 在此环境未能解析 GitHub 主机名，远端空仓库状态来自 GitHub 连接器。

从仓库根目录检查基线，再在有权写入 Git 元数据的终端创建首个本地提交及后续工程分支：

```sh
git status --short --branch
git remote get-url origin
git check-ignore -v .env .env.local .local/postgres node_modules/pkg .next/cache
git add -- AGENTS.md .gitignore .specify/memory/constitution.md docs specs
git diff --cached --check
git commit -m "Establish project documentation baseline"
git switch -c chore/bootstrap-local-dev
```

先检查暂存内容再提交。示例环境文件、项目宪章和接口契约应可追踪。其余开发工作使用独立分支，多 Agent 并行时各自使用独立工作树，见 `AGENTS.md`。首次推送是独立操作。

## 工具与本机状态

| 项目 | 实测 | 状态 |
| --- | --- | --- |
| Go | 1.26.4。使用独立缓存执行临时程序，编译并运行成功。 | 可用，项目尚无 `go.mod`。 |
| Node.js / npm | 26.13.1 / 11.20.0。Node 运行探针通过。 | 当前机器满足 Next.js 官方最低 Node.js 要求，项目版本仍需随应用清单锁定。 [Next.js 环境要求](https://nextjs.org/docs/app/getting-started/installation#system-requirements) |
| Docker CLI | 29.5.3，默认上下文为 Colima。 | 客户端可用；本次访问 Docker socket 被拒，未验证运行容器。 |
| Colima | 0.10.3。 | `colima status` 报告未运行。 |
| Compose | 独立 `docker-compose` 5.1.4。 | 最小配置解析通过；`docker compose` 子命令不可用。 |
| 数据及邮件 | 工作区尚无 Compose 配置；未在 PATH 找到 `psql` 或 `pg_isready`。 | PostgreSQL 与测试邮件服务待验证。主机无需另外安装数据库客户端即可选择容器内的工具。 |
| 工作流工具 | `gh` 2.99.0、`uv` 0.13.10、Python 3.9.6。 | 可查询版本。未在 PATH 找到 `specify`；项目宪章已按其文件惯例放置。 |

在有权管理本机容器进程的终端中，用 `colima status` 核对状态；如果未运行，再执行 `colima start`。使用 `docker info` 验证引擎连通性，Compose 采用本机已验证的 `docker-compose` 命令。实际服务配置建立后才运行项目容器、迁移和测试邮件。当前检查没有拉取镜像或启动任何容器。

## 工作区入口

- 项目宪章：`.specify/memory/constitution.md`。
- 公开示例配置可提交；本机凭据、测试数据和构建输出按 `.gitignore` 管理。
- 本地服务与部署演练：`docs/operations/RUNBOOK.md`。项目工程基座将提供应用清单、版本约束、容器配置及可复跑的启动步骤。
