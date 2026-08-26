# LexFlow 跨语种法律文书协作平台

LexFlow 是面向委托协调员、译员、法律复核人、领域专家和合规管理员的生产级 Go 后端。它以案件为隔离边界，管理跨语种文书从受理、分派、翻译、复核、客户确认到封存与销毁的完整生命周期。AI 生成内容只能作为带来源标识的待审版本，任何交付都必须经过人工法律复核。

## 核心能力

- 真实 SQLite 持久化、版本化迁移、外键和业务唯一约束。
- 可撤销服务器会话、过期处理、角色与案件成员双重授权。
- 案件和文书状态机、不可篡改翻译版本链、签收与销毁凭证。
- 译员容量、司法时区截止时间、冲突分派和乐观并发控制。
- 持久化 worker 租约、重试、超时升级和进程重启恢复。
- 幂等请求、结构化审计、统一 HTTP 错误和 context 传播。

## 本地运行

需要 Go 1.25 或兼容版本。服务不依赖在线 API。

```sh
cp .env.example .env
mkdir -p data
go run ./cmd/server
```

主要配置均以 `LEGAL_` 为前缀。首次启动会按 `LEGAL_BOOTSTRAP_EMAIL` 和 `LEGAL_BOOTSTRAP_PASSWORD` 创建合规管理员；生产环境必须覆盖示例密码。

## API 概览

- `GET /healthz`、`GET /readyz`
- `POST /v1/auth/login`、`POST /v1/auth/logout`、`GET /v1/auth/me`
- `POST /v1/cases`、`GET /v1/cases`、`GET /v1/cases/{id}`
- `POST /v1/cases/{id}/assignments`、`POST /v1/cases/{id}/withdraw`
- `POST /v1/documents/{id}/versions`、`POST /v1/versions/{id}/reviews`
- `POST /v1/cases/{id}/confirm`、`POST /v1/cases/{id}/archive`、`POST /v1/cases/{id}/destroy`

除健康端点和登录外，所有请求需要 `Authorization: Bearer <token>`。错误响应包含稳定 `code`、可读 `message` 和 `request_id`。

## 质量命令

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go build ./...
```

## 容器

```sh
docker build -t lexflow:local .
docker run --rm -p 8080:8080 -e LEGAL_BOOTSTRAP_PASSWORD=set-a-strong-secret-here lexflow:local
```

根 `Dockerfile` 运行编译后二进制；`benzhi.Dockerfile` 保留 Go 工具链，便于在隔离容器内离线复现构建与测试。
