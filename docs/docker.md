# Docker 部署

镜像是多阶段构建：第一阶段用 bun 构建前端，第二阶段把前端产物复制到
`pkg/webui/static/` 后编译 Go，由 `go:embed` 在编译期嵌进二进制
（见 `pkg/webui/embed.go`）。最终镜像（`alpine:3.24`）只包含一个静态链接的
二进制，没有单独的静态文件目录，进程以非 root 的 `app` 用户（uid/gid 1000）运行。

因为使用纯 Go 的 `modernc.org/sqlite`，构建时 `CGO_ENABLED=0`，不需要 gcc。

## 本地运行

默认使用 SQLite：

```bash
docker compose up --build
```

数据库文件通过 `./data` 挂载持久化到宿主机。容器以 uid 1000 运行，Linux 主机上
首次启动前需 `mkdir -p data && sudo chown 1000:1000 data`（macOS/Windows 的
Docker Desktop 会自动处理）。compose 未设置 `APP_ENV` / `ENCRYPTION_KEY`，
默认是开发模式、凭据明文存储；对外提供服务前按下面「部署到生产环境」补齐。

启用附带的 PostgreSQL：compose 里的 `app` 服务把 `DB_DRIVER: sqlite` 写死了，
也没有透传任何 `DB_*` 环境变量，所以光起 postgres 服务、或在宿主机上
`export DB_DRIVER=postgres` 都不会生效，必须改 `docker-compose.yml` 中 `app`
的 `environment`（或用 override 文件覆盖）：

```yaml
# app.environment 里改/加：
DB_DRIVER: postgres
DB_HOST: postgres        # compose 服务名，不是 localhost
DB_PORT: 5432
DB_USERNAME: postgres    # 与下面 postgres 服务的 POSTGRES_USER 一致
DB_PASSWORD: "..."       # 与 POSTGRES_PASSWORD 一致；compose 里的现值只是本地示例，务必改掉
DB_NAME: emailbox        # 与 POSTGRES_DB 一致
DB_SSLMODE: disable
```

```bash
docker compose --profile postgres up -d --build
```

注意 postgres 服务把 `5432` 发布到了宿主机，生产环境应删掉该端口映射。
迁移会在应用启动时按当前数据库方言自动执行，无需手动操作。

## 只构建镜像

```bash
make docker              # 等价于 docker build -t emailbox .
```

不需要先跑 `make build`：Dockerfile 自带完整构建阶段，而 `.dockerignore`
会把本地的 `web/dist`、`pkg/webui/static`、`server` 排除在构建上下文之外，
镜像里嵌的一定是本次构建的前端产物。

## 发布到 GitHub Container Registry

四个工作流的实际触发条件（以 `.github/workflows/` 下各文件为准）：

| 工作流 | 触发 | 做什么 |
|---|---|---|
| `docker-publish.yml` | push 到 `main`、push `v*` tag、手动 `workflow_dispatch` | 先跑 vet + 前后端测试，再构建 `linux/amd64` + `linux/arm64` 镜像推 GHCR：main 推 `latest`、`main`、`sha-<短哈希>`，tag 推同名版本 tag |
| `build.yml` | push `v*` tag | 同样构建双架构镜像并推同名版本 tag（与上一条在 tag 时重复，见下） |
| `release.yml` | push `v*` tag | 创建 GitHub Release（changelog 由提交记录生成） |
| `desktop.yml` | push `v*` tag | 构建 macOS arm64 / Windows x64 / Linux x64 桌面包并挂到 Release |

镜像名由仓库名小写化得到，本仓库即 `ghcr.io/xd88dx/emailbox`；fork 后自动变成
`ghcr.io/<你的 owner 小写>/emailbox`。工作流都使用仓库内置的 `GITHUB_TOKEN`，
GHCR 推送无需 Docker Hub 凭据或 classic PAT。

注意：打 `v*` tag 时 `docker-publish.yml` 与 `build.yml` 会**同时**构建并推送
同一个版本 tag，后完成者覆盖先完成者。两者产物等价（同一 Dockerfile、双架构），
但重复消耗 CI 且最终 digest 取决于谁后完成；如要消除重复，需删掉其中一个
工作流（本文档不替仓库做这个决定）。

例如发布一个版本（把 `<版本>` 换成实际 tag）：

```bash
git tag v<版本>
git push origin v<版本>

docker pull ghcr.io/xd88dx/emailbox:v<版本>
# 日常跟随 main 则拉 latest：
docker pull ghcr.io/xd88dx/emailbox:latest
```

GHCR 首次创建的软件包默认为私有。如需让未登录用户直接拉取，在 GitHub 的软件包页面进入
`Package settings`，将可见性设为 `Public`；这个变更不可逆。

## 部署到生产环境

`docker-compose.yml` 里的配置面向本地开发，直接用于生产至少需要调整这几处：

```yaml
environment:
  # 生产模式：缺 ENCRYPTION_KEY 时由「启动告警」升级为「启动失败」
  APP_ENV: "production"
  # 邮箱凭据的加密密钥（make gen-key 生成）。它必须与数据卷一起备份，
  # 且不能每次部署重新生成——密钥变了，已存的凭据就全部解不开了
  ENCRYPTION_KEY: "..."
  # HTTPS 部署必须为 true，否则会话 Cookie 可能被明文传输
  COOKIE_SECURE: "true"
  # 允许跨域的前端来源，不接受 *，配置非法会在启动时报错退出
  CORS_ALLOW_ORIGINS: "https://app.example.com"
  # 位于 Nginx / 云负载均衡之后时必须为 true，
  # 否则限流会把所有用户当成同一个 IP，一个人触发就会导致全站无法登录
  TRUST_PROXY: "true"
```

完整配置项见 [`configuration.md`](configuration.md)。

## 已知限制

默认的 SQLite 只有一个写连接，批量导入与批量刷新会串行；托管量上来之后
用附带的 PostgreSQL profile（见上）。

以下几点尚未处理，正式部署前建议自行加固：

- **容器以非 root 的 `app` 用户（uid/gid 1000）运行**，二进制为 root 属主、
  只读可执行。代价是挂载的 `./data` 在 Linux 主机上必须预先
  `chown 1000:1000`，否则 SQLite 建不了库文件、启动即失败。
- **运行阶段基于 `alpine:3.24`**，已固定版本（构建阶段为
  `oven/bun:1.4.2-alpine` 与 `golang:1.27-alpine`），同一 commit 重复构建
  运行时一致；升级靠改 Dockerfile 里的版本号。
- **镜像内没有时区数据**（未装 `tzdata`，代码也未导入 `time/tzdata`）。
  配额的每日计数按 `Asia/Shanghai` 跨天（`pkg/quota` 的 `DefaultTimezone`），
  `time.LoadLocation` 失败时代码静默回退 UTC——后果是每日配额在 UTC 午夜
  （北京时间 08:00）重置，而不是北京时间午夜。需要按北京时间跨天时，
  在运行阶段加装 `tzdata` 或在代码中导入 `time/tzdata` 后重新构建。
- **没有健康检查**。原先探测 `/api/v1/health` 的那个已随接口一起删除：它返回静态 JSON，
  不碰数据库也不看静态文件，前端资源缺失或数据库不可用时照样 200——除了「进程还在」
  什么都测不出，而进程没了本来也不需要它来发现。要加回健康检查的话，
  应探测一个真的会因依赖故障而失败的端点，不要再放静态探针。
- **Go 模块代理默认官方源**：Dockerfile 里 `ARG GOPROXY=https://proxy.golang.org,direct`。
  官方源不可达时用构建参数覆盖，例如
  `docker build --build-arg GOPROXY=https://goproxy.cn,direct .`。
