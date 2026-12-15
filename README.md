# Go AI Gateway

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-WAL-003B57?style=flat-square&logo=sqlite&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-blue?style=flat-square)

An HTTP gateway that exposes an OpenAI Responses-style API to clients and adapts requests, responses, and SSE streams to each upstream provider's native API:

- **OpenAI**: Responses API (`/v1/responses`)
- **Google Gemini**: Interactions API (`/v1beta/interactions`)
- **Anthropic Claude**: Messages API (`/v1/messages`)
- **xAI & DeepSeek**: Responses-compatible APIs (`/v1/responses`)

This repository succeeds [0xRightc/ai-gateway](https://github.com/0xRightc/ai-gateway) (Python); active development continues here while the Python repository remains as an earlier reference implementation.

## Architecture

```text
Client (Responses API)                    MCP Client
  |                                         |
  v                                         v
HTTP Router ----------------------------> MCP Server (POST /mcp/v1)
  |                                         |
  v                                         |
Request Builder                             |
  |                                         |
  v                                         v
ChatFlow ------------------------------> Tool Runtime (Local Tools)
  |
  v
Provider Runner
  |
  v
Provider Adapter / Converter
  |
  v
Upstream Native API
```

Core components:
- **HTTP Router (`internal/routers`)**: Standard-library `net/http` mux with constant-time Bearer token authentication (`Authorization: Bearer <GATEWAY>`) and frontend header extraction.
- **Request Builders (`internal/routers/buildbody`, `internal/routers/compatbody`)**: Unmarshal client Responses payloads, apply model regex allowlists, resolve stateful continuation IDs, filter/inject tools, and serialize upstream bodies with deterministic JSON key ordering (`encoding/json/v2`).
- **ChatFlow (`internal/services/chatflow`)**: State machine managing streaming/non-streaming execution, SSE event interception, local tool continuation loops, and asynchronous usage/state persistence.
- **Provider Runners & Converters (`internal/services/providerRunner`, `claudeconv`, `geminiconv`, `*adapter`)**: Stream and non-stream translation between upstream native schemas and OpenAI Responses events, plus upstream HTTP retry with backoff (`internal/apiclient`).
- **Tool Runtime & MCP Server (`internal/toolruntime`, `internal/mcp`)**: Reflection-based JSON Schema generation, local tool execution (`GetTime`, `GetUsage`, `WebSearch`), provider-native tool catalog injection, and a Streamable HTTP MCP endpoint.
- **Persistence & Caching (`internal/database`, `internal/models`, `internal/servicescache`)**: SQLite (WAL mode via GORM) for token usage and provider state IDs with scheduled retention cleanup, TTL model-list cache with `singleflight` deduplication, and in-memory temporary tool-call cache.

## Provider Support

| Provider | Upstream API | State Handling | Reasoning / Thinking | Tool Support |
| :--- | :--- | :--- | :--- | :--- |
| **OpenAI** | Responses API (`/v1/responses`) | Stateful (`previous_response_id`) or stateless | `effort`, `summary`, `mode`, `context` | Native (`web_search`), Gateway Internal Tools, external / MCP tools |
| **Gemini** | Interactions API (`/v1beta/interactions`) | Stateful (`previous_interaction_id`) or stateless; tool continuation requires stateful mode | `thinking_level`, `thinking_summaries` | Native (`google_search`), Gateway Internal Tools (stateful only), external / MCP tools |
| **Claude** | Messages API (`/v1/messages`) | Stateless | Adaptive `thinking` + `output_config.effort`; thinking signature preserved within the same tool-call turn | External / MCP function tools only; Claude native server-side tools and Gateway Internal Tools are not supported |
| **xAI** | Responses-compatible (`/v1/responses`) | Stateful (`previous_response_id`) or stateless; `previous_response_id` is incompatible with Zero Data Retention (ZDR) | `effort` (mapped gear) | Native (`web_search`, `x_search`), external / MCP tools |
| **DeepSeek** | Responses-compatible (`/v1/responses`) | Stateless | Passed through via Responses-compatible fields | Native (`deepseek_web_search`, `deepseek_read_url`, `web_search`), external / MCP tools |

Constraints and behaviors:
- Provider-native tool availability depends on the upstream provider and selected model.
- DeepSeek native tools are filtered per model before forwarding: `deepseek-v4-pro` keeps `web_search` and strips `deepseek_web_search` / `deepseek_read_url`; `deepseek-flash` keeps `deepseek_web_search` / `deepseek_read_url` and strips `web_search`.
- Non-streaming responses (`stream: false`) do not execute tool calls across adapters.
- Automatic context compaction (`context_management`) is disabled by default; see `internal/schemas/openaiRespdto.go`.

## API Endpoints

All endpoints require `Authorization: Bearer <GATEWAY>`. `POST /*/v1/responses` endpoints also require the configured frontend's user, conversation, and message headers.

```text
# Responses
POST /openai/v1/responses
POST /gemini/v1/responses
POST /claude/v1/responses
POST /xai/v1/responses
POST /deepseek/v1/responses

# Models
GET  /openai/v1/models
GET  /gemini/v1/models
GET  /claude/v1/models
GET  /xai/v1/models
GET  /deepseek/v1/models

# MCP Server (Streamable HTTP, mounted only when server.EnableMCP is true)
POST /mcp/v1
```

The MCP endpoint pins protocol version `2025-11-25` and implements `initialize`, `ping`, `tools/list`, `tools/call`, `notifications/initialized`, and `notifications/cancelled`. Registered built-in tools are `GetTime`, `GetUsage`, and `WebSearch` (enabled when `web_search` is configured).

## Tool Orchestration

1. **Provider Native Tools (`provider.<name>.NativeTools`)**: Injected into the upstream payload from the built-in catalog and executed by the upstream provider.
2. **Gateway Internal Tools (`provider.<name>.EnableInternalTools`)**: Injected, intercepted from SSE streams, executed locally by the gateway, and submitted in follow-up upstream requests. Supported for **OpenAI** and **Gemini** only.
3. **Built-in MCP Server (`server.EnableMCP`)**: Exposes built-in tool discovery and execution at `POST /mcp/v1`; multi-turn orchestration is handled by the MCP client.

Configuration constraints:
- `server.EnableMCP` and `provider.<name>.EnableInternalTools` are mutually exclusive across all providers.
- Within a provider, `EnableInternalTools` and a non-empty `NativeTools` list are mutually exclusive.
- Disabling `EnableMCP` or `EnableInternalTools` does not prevent clients from submitting external function tools or using external MCP servers.

## Quick Start

### Docker Compose

Pre-built multi-arch images (`ghcr.io/0xrightc/go-ai-gateway`, `linux/amd64` and `linux/arm64`) are built by GitHub Actions on `v*` tags or manual `workflow_dispatch`. If no tag has been published yet, build the image locally first:

```bash
docker build -t ghcr.io/0xrightc/go-ai-gateway:latest .
```

1. Copy `.env.example` to `.env` and set `GATEWAY`:
   ```bash
   cp .env.example .env
   ```
2. Run once to generate the runtime configuration template:
   ```bash
   docker compose up
   ```
   When `runtime_config/settings_config.yaml` is absent, the process writes the embedded template and exits.
3. Edit `runtime_config/settings_config.yaml` to enable the required providers, and uncomment/fill the corresponding keys in `.env` (unrecognized keys or empty values fail startup validation).
4. Start the service:
   ```bash
   docker compose up -d
   ```

Default listen address: `0.0.0.0:3330`. Full configuration reference: [`internal/configstore/templates/settings.yaml`](internal/configstore/templates/settings.yaml).

### Local Build

Requires **Go 1.27** and a C compiler (`CGO_ENABLED=1` for `mattn/go-sqlite3`).

```bash
cp .env.example .env
go mod download
go run .
```

First-run configuration generation behaves identically to Docker Compose.

## Client Integrations

Supported frontends (`frontend.name` in `settings_config.yaml`): **LibreChat** and **OpenWebUI**.

- **LibreChat**: Reference configuration is available at [`docs/librechat.yaml`](docs/librechat.yaml), covering per-provider endpoints (`/*/v1`), `${GATEWAY_KEY}` bearer auth, forwarded headers (`X-Gateway-User-Id`, `X-Gateway-Chat-Id`, `X-Gateway-Message-Id`, `X-Gateway-Parent-Id`), a utility task endpoint (`X-Gateway-Task: title`), and the built-in MCP server (`/mcp/v1`). Update the gateway host address (`127.0.0.1:3330`) and model defaults for your deployment.
- **OpenWebUI**: Requires `ENABLE_FORWARD_USER_INFO_HEADERS=true` and custom forwarded headers `X-OpenWebUI-Task`, `X-OpenWebUI-Message-Id`, and `X-OpenWebUI-Parent-Message-Id`.

## Protocol Research

Raw upstream API request/response captures, SSE streams, and protocol notes are archived at [0xRightc/llm-api-payloads](https://github.com/0xRightc/llm-api-payloads).

## License

[MIT License](LICENSE).
