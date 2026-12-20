# smallmi · 研发小蜜

<img src="assets/brand/logo.png" alt="研发小蜜 Logo：带代码符号的小蜜蜂" width="280">

研发小蜜的 Go HTTP 服务入口，带启动 Banner 和优雅退出。

## 运行

需要 Go 1.26 或更高版本。

```bash
go mod tidy
go run ./cmd/server
```

启动时会打印小蜜蜂字符图案、`SMALLMI` 艺术字和“研发小蜜”名称。
首次运行可以从示例创建本地配置。服务启动时会读取项目根目录的 `.env` 文件，并将配置加载到类型化的 `config.Config` 对象中：

```bash
cp .env.example .env
```

默认监听 `:8080`，修改 `.env` 中的 `HTTP_ADDR` 即可调整地址：

```dotenv
HTTP_ADDR=127.0.0.1:8081
```

修改配置时，请同时更新 `config.Config` 和 `.env.example`。业务代码只使用 `Config` 对象，不要直接读取环境变量。

```bash
go run ./cmd/server
```

健康检查地址为 `/healthz`。收到 `SIGINT` 或 `SIGTERM` 后，服务最多等待 5 秒，让正在处理的 HTTP 请求完成。

## Logo

蜜蜂表达“小蜜”助手的形象，`</>` 表达软件研发。
透明背景 PNG 位于 [assets/brand/logo.png](assets/brand/logo.png)，设计说明和生成提示词见 [Logo 说明](assets/brand/README.md)。
