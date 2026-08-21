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
      response_header_timeout_seconds: 75
      first_byte_timeout_seconds: 110
      bootstrap_retries: 1
      retry_backoff_ms: 750
```

Restart CLIProxyAPI. The plugin binds the loopback port before registration completes, so the listener is ready when CPA starts serving requests.

## One-page provider setup

Open **AgentRouter Setup** from the CPA Management Center sidebar:

1. Select Claude/Anthropic or OpenAI-compatible protocol, then enter the AgentRouter upstream URL and API key.
2. Select **Discover models**, then choose the models to add to CPA.
3. Select **Test and save to CPA**. The test sends one request with a maximum output of 1 token.
4. After the test succeeds, Claude removes a trailing `/v1`, updates the plugin upstream, and writes `claude-api-key`; OpenAI compatibility adds `/v1` when needed and writes `openai-compatibility` directly.

Claude traffic uses the usage-fix sidecar. OpenAI traffic connects directly to the normalized upstream and is not processed by the Claude-specific SSE rewriter.

The page persists changes through CPA's official Management API and hot reloads them. Existing Claude providers are preserved; an entry with the same API key and sidecar URL is updated instead of duplicated.

If the Management Center did not remember the login password, the plugin page asks for the CPA management key again. The upstream API key is not stored by the plugin or in browser storage; it is only persisted by CPA through its normal provider configuration.

## Status

The plugin exposes:

```text
GET /v0/management/plugins/agentrouter-usagefix/status
POST /v0/management/plugins/agentrouter-usagefix/discover-models
POST /v0/management/plugins/agentrouter-usagefix/test-upstream
GET /v0/resource/plugins/agentrouter-usagefix/status
GET http://127.0.0.1:8328/_agentrouter_usagefix/healthz
```

The status includes request counts, retry attempts, stripped thinking blocks, upstream status diagnostics, active streams, rewritten SSE lines, and parse failures. It never includes API keys, request bodies, or upstream error bodies.

## Safety behavior

- The listener must use a loopback address.
- Request bodies are buffered up to 64 MiB so bootstrap retries can replay the exact payload.
- Before a downstream response starts, transport failures and HTTP 429/500/502/503/504 responses are retried within one total first-byte budget. `Retry-After` is honored when possible.
- Historical `thinking` and `redacted_thinking` blocks are removed from `/v1/messages` because their signatures are not portable across AgentRouter routes.
- Upstream error status, request/trace IDs, and a bounded redacted body excerpt are logged for diagnostics.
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
