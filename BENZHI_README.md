# 涉外法律翻译协作服务

这是一个面向跨司法辖区法律文书翻译团队的 Go 后端。服务管理案件受理、保密分级、人员分派、版本链、法律复核、客户签收、封存销毁和审计证据。

## 构建

项目要求 Go 1.25 或兼容的新版本工具链。

```sh
GOTOOLCHAIN=local go mod download
GOTOOLCHAIN=local go build ./...
```

## 运行

复制 `.env.example` 中需要的环境变量，至少设置数据库路径和首次启动管理员凭据，然后执行：

```sh
go run ./cmd/server
```

默认监听 `:8080`，存活检查为 `/healthz`，就绪检查为 `/readyz`。

## 测试

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

测试使用临时 SQLite 数据库，不需要在线服务。

## Docker

```sh
./build_benzhi_docker.sh legal-translation-go:benzhi
docker run --rm -p 8080:8080 legal-translation-go:benzhi
```

镜像保留 Go 工具链和依赖缓存，可在容器内离线构建与测试。
