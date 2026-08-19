# cpa-agentrouter-usagefix

A native CLIProxyAPI plugin that starts an embedded loopback HTTP sidecar, removes AgentRouter's synthetic all-zero top-level `usage`, and merges Anthropic's split start/delta usage into one final usage object. This allows CLIProxyAPI's built-in Claude usage parser to record complete token counts.

## Why

Some AgentRouter Claude streams contain both:

- a synthetic top-level `usage` object whose token fields are all zero; and
- the real Anthropic usage under `message.usage` or `message_delta.usage`.

CLIProxyAPI v7.2.136 can publish the first zero usage it sees and ignore the later real usage. This plugin fixes the stream before it reaches `ClaudeExecutor`, without replacing the CLIProxyAPI binary.

## Install

Download the Linux AMD64 shared library from Releases, then install it in the CPA plugin directory:

```bash
install -m 0755 agentrouter-usagefix-linux-amd64.so \
  /path/to/cliproxyapi/plugins/linux/amd64/agentrouter-usagefix.so
```

Configure the plugin and point the Claude upstream at its loopback listener:

```yaml
claude-api-key:
  - api-key: "your-agentrouter-key"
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

Restart CLIProxyAPI. The plugin binds the loopback port before registration completes, so the listener is ready when CPA starts serving requests.

## Status

The plugin exposes:

```text
GET /v0/management/plugins/agentrouter-usagefix/status
GET /v0/resource/plugins/agentrouter-usagefix/status
GET http://127.0.0.1:8328/_agentrouter_usagefix/healthz
```

The status includes request counts, active streams, rewritten SSE lines, parse failures, and upstream errors. It never includes API keys or request bodies.

## Safety behavior

- The listener must use a loopback address.
- All-zero top-level token usage objects are removed.
- Input/cache usage from `message_start.message.usage` is merged into the final non-zero `message_delta.usage`.
- Nested and non-zero usage values are preserved.
- Invalid or unrecognized SSE data is passed through unchanged.
- Non-SSE responses are passed through unchanged.
- Hop-by-hop headers are removed and upstream compression is disabled.
- Streaming responses are flushed line by line.

## Build

Requirements: Go, a C compiler, and CGO.

```bash
go test ./...
VERSION=v0.1.0 ./build.sh
```

## Rollback

Change the Claude `base-url` back to `https://agentrouter.org`, then disable or remove the plugin.

## License

MIT
