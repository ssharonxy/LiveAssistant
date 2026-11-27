# LiveAssistant Network Agent

该 Agent 为本机 H5 页面提供网络接口、路由、快照变化和指定接口 TCP 连通性能力。它只监听 `127.0.0.1`，网络选择配置保存到 macOS 用户目录下的 `~/Library/Application Support/LiveAssistant/network-selection.json`。

## 启动

在仓库根目录执行：

```bash
go run ./network-agent
```

也可以进入 `network-agent` 目录后执行 `go run .`。

然后打开 [http://127.0.0.1:17890/network.html](http://127.0.0.1:17890/network.html)。

常用参数：

```bash
go run ./network-agent -addr 127.0.0.1:17890 -poll-interval 5s
```

## Intel macOS 构建

```bash
CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o dist/LiveAssistantAgent ./network-agent
```

Apple Silicon 构建使用 `GOARCH=arm64`。当前实现使用 Go 标准库和 macOS socket 绑定参数，不需要 Python 或 CGO。

## API

页面先调用 `GET /api/v1/session` 获取随机启动 Token。其余 API 使用 `X-LiveAssistant-Token` 请求头，WebSocket 使用同一 Token。

- `GET /api/v1/network/interfaces`
- `GET /api/v1/network/snapshot`
- `PUT /api/v1/network/selection`
- `GET /api/v1/network/route?target=<ip>`
- `POST /api/v1/network/connectivity`
- `GET /api/v1/events`
