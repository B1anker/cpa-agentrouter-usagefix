# cpa-agentrouter-usagefix

这是一个 CLIProxyAPI 原生插件。插件随 CPA 加载，在进程内启动仅监听回环地址的 HTTP sidecar，删除 AgentRouter Claude SSE 事件顶层伪造的全零 `usage`，并把 Anthropic 分散在 start/delta 中的 usage 合并成最终一条完整记录：

- `message_start.message.usage`
- `message_delta.usage`

这样无需替换 CLIProxyAPI 主程序，内置 `ClaudeExecutor` 就能统计真实 Token。

## 安装

从 Releases 下载 Linux AMD64 插件：

```bash
install -m 0755 agentrouter-usagefix-linux-amd64.so \
  /path/to/cliproxyapi/plugins/linux/amd64/agentrouter-usagefix.so
```

配置：

```yaml
claude-api-key:
  - api-key: "你的 AgentRouter Key"
    base-url: "http://127.0.0.1:8328"
    headers:
      User-Agent: "claude-cli/2.1.235 (external, cli)"
    models:
      - name: "claude-opus-5"

plugins:
  enabled: true
  dir: "plugins"
  configs:
    agentrouter-usagefix:
      enabled: true
      listen: "127.0.0.1:8328"
      upstream_url: "https://agentrouter.org"
```

重启 CLIProxyAPI 即可。插件会在注册完成前绑定端口，避免 CPA 已开始处理请求但 sidecar 尚未就绪。

## 状态接口

```text
GET /v0/management/plugins/agentrouter-usagefix/status
GET /v0/resource/plugins/agentrouter-usagefix/status
GET http://127.0.0.1:8328/_agentrouter_usagefix/healthz
```

状态包含请求数、当前流数量、已修正 SSE 行数、解析失败数和上游错误数，不包含 API Key 或请求正文。

## 安全策略

- 强制监听回环地址，拒绝 `0.0.0.0`。
- 删除 Token 字段全部为 0 的顶层 usage。
- 把 `message_start.message.usage` 中的输入/缓存 Token 合并到最终非零的 `message_delta.usage`。
- 保留嵌套 usage 和任何非零 usage 数值。
- SSE JSON 解析失败时原样放行。
- 非 SSE 响应原样转发。
- 逐行刷新，不缓存流式响应。

## 构建

需要 Go、C 编译器和 CGO：

```bash
go test ./...
VERSION=v0.1.0 ./build.sh
```

## 回滚

把 Claude `base-url` 改回 `https://agentrouter.org`，然后禁用或删除插件。

## License

MIT
