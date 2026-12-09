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
      response_header_timeout_seconds: 75
      first_byte_timeout_seconds: 110
      bootstrap_retries: 1
      retry_backoff_ms: 750
```

重启 CLIProxyAPI 即可。插件会在注册完成前绑定端口，避免 CPA 已开始处理请求但 sidecar 尚未就绪。

## 插件内一键接入

在 CPA 管理中心打开侧边栏的 **AgentRouter 接入**：

填写 AgentRouter 上游地址和 API Key，点击“获取模型”，然后勾选要接入的模型。页面会在模型旁显示按上游模型 ID 推断的协议。

| 模型 | 上游协议 |
| --- | --- |
| GPT、DeepSeek | OpenAI Responses |
| Gemini | Gemini GenerateContent |
| Claude | 经本地 sidecar 转发的 Claude Messages |
| 其他模型 | OpenAI Compatible / Chat Completions |

页面按各自协议测试新增模型，全部通过后经 CPA v8 管理 API 一次写入。新客户端 ID 使用 `agent-router/<别名>`，已有提供商的模型 ID 继续可用。模型 ID 与已有路由冲突时会取消整批写入。重新获取目录时，以新返回的目录为准，之前手动添加的条目也会清除。

如果管理中心没有记住登录密码，插件页会要求再次输入 CPA 管理密钥。上游 API Key 不会保存在插件内，也不会写入浏览器存储；最终只由 CPA 保存到正常配置中。

### 管理中心的“从端点拉取”和“连通性测试”

CPA 管理中心默认按所选提供商的协议直接查询上游。要让 AgentRouter Codex 提供商的“从端点拉取”复用插件目录，可为已安装的 CPA v8 管理页面加上适配：

```bash
python3 scripts/patch-management-catalog.py /path/to/cliproxyapi/static/management.html
```

脚本会先备份原页面。刷新管理中心后，未设置专用代理的 AgentRouter Codex 提供商会通过当前 CPA 连接把目录请求转给插件。管理中心更新替换该文件后，重新运行脚本即可恢复适配。

AgentRouter Codex 连通性测试会直接向 `/v1/responses` 发送简短 HTTP 请求。优先使用提供商显式配置的 `User-Agent` 和 `originator`，缺少客户端请求头时使用 Codex 默认值。Claude 接入测试请求 `/v1/messages`，缺少 Claude 客户端 UA 时使用 Claude Code 的默认 UA。

## 状态接口

```text
GET /v0/management/plugins/agentrouter-usagefix/status
POST /v0/management/plugins/agentrouter-usagefix/discover-models
POST /v0/management/plugins/agentrouter-usagefix/test-upstream
GET /v0/resource/plugins/agentrouter-usagefix/status
GET http://127.0.0.1:8328/_agentrouter_usagefix/healthz
```

状态包含请求数、重试次数、已删除 thinking block 数、上游状态诊断、当前流数量、已修正 SSE 行数和解析失败数；不包含 API Key、请求正文或上游错误正文。

## 安全策略

- 强制监听回环地址，拒绝 `0.0.0.0`。
- 最多缓冲 64 MiB 请求体，确保首包重试时能逐字节重放。
- 下游响应开始前，对传输失败和 HTTP 429/500/502/503/504 在统一首包预算内重试，并尽可能遵守 `Retry-After`。
- 转发 `/v1/messages` 前删除历史 `thinking` 和 `redacted_thinking` block，避免跨 AgentRouter 路由重放无效签名。
- 日志记录上游状态、request/trace ID 和限长脱敏错误摘要，便于诊断。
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

修改内嵌页面时，先运行 `npm --prefix ui ci` 和 `npm --prefix ui run build` 更新 Go 嵌入的资源。

## 回滚

把 Claude `base-url` 改回 `https://agentrouter.org`，然后禁用或删除插件。

## License

MIT
