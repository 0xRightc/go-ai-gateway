# Go AI Gateway

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-WAL-003B57?style=flat-square&logo=sqlite&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-blue?style=flat-square)

Go AI Gateway accepts requests in the OpenAI Responses API format and forwards them to configured upstream providers. It converts upstream responses and streaming events into Responses API responses for the client.

Supported upstream APIs:

- **OpenAI** — Responses API (`/v1/responses`)
- **Google Gemini** — Interactions API (`/v1beta/interactions`)
- **Anthropic Claude** — Messages API (`/v1/messages`)
- **xAI** — Responses API (`/v1/responses`)
- **DeepSeek** — Responses-compatible API (`/v1/responses`)

The Python implementation is available in [0xRightc/ai-gateway](https://github.com/0xRightc/ai-gateway). Development of the Go implementation takes place in this repository.

## Request Flow

```text
Responses client                    MCP client
      |                                  |
      v                                  v
HTTP router                         MCP endpoint
      |                                  |
      v                                  v
Request builder                    Tool runtime
      |
      v
ChatFlow <-----------------------> Tool runtime
      |
      v
Provider runner
      |
      v
Provider adapter / converter
      |
      v
Upstream API
```

## Packages

| Package | Responsibility |
| :--- | :--- |
| `internal/routers` | HTTP routes, authentication, and frontend request metadata. |
| `internal/routers/buildbody` | Parses Responses requests and builds provider-specific request bodies. |
| `internal/routers/compatbody` | Builds requests for Responses-compatible upstream APIs. |
| `internal/services/chatflow` | Runs streaming and non-streaming requests, intercepts SSE events, and manages local tool continuation. |
| `internal/services/providerRunner` | Sends requests through the provider execution path. |
| `internal/services/*adapter`, `internal/services/*conv` | Provider adapters and protocol converters. |
| `internal/toolruntime`, `internal/mcp` | Local tool registration, schema generation, execution, and the MCP endpoint. |
| `internal/database`, `internal/models`, `internal/servicescache` | SQLite persistence, model-list caching, and temporary tool-call state. |
| `internal/apiclient` | Upstream HTTP requests and retry handling. |

## Provider Support

| Provider | Upstream API | State | Reasoning / Thinking | Tools |
| :--- | :--- | :--- | :--- | :--- |
| **OpenAI** | Responses API | Stateful (`previous_response_id`) or stateless | `effort`, `summary`, `mode`, `context` | Native `web_search`; Gateway Internal Tools; client function and MCP tools |
| **Gemini** | Interactions API | Stateful (`previous_interaction_id`) or stateless; tool continuation requires stateful mode | `thinking_level`, `thinking_summaries` | Native `google_search`; Gateway Internal Tools (stateful only); client function and MCP tools |
| **Claude** | Messages API | Stateless | Adaptive `thinking`, `output_config.effort`; thinking signatures are retained within the same tool-call turn | Client function and MCP tools; Claude server-side tools and Gateway Internal Tools are not supported |
| **xAI** | Responses API | Stateful (`previous_response_id`) or stateless; stateful requests are incompatible with Zero Data Retention (ZDR) | `effort` | Native `web_search` and `x_search`; client function and MCP tools |
| **DeepSeek** | Responses-compatible API | Stateless | Responses-compatible reasoning fields are passed through | Native `web_search`, `deepseek_web_search`, and `deepseek_read_url`; client function and MCP tools |

Notes:

- Native tool availability depends on the provider and selected model.
- DeepSeek native tools are filtered by model. `deepseek-v4-pro` uses `web_search`; `deepseek-flash` uses `deepseek_web_search` and `deepseek_read_url`.
- Gateway-managed tool execution and continuation use the streaming path. Non-streaming requests return a single normalized response.
- OpenAI context compaction (`context_management`) is not sent by default. See `internal/schemas/openaiRespdto.go`.

## HTTP Endpoints

All endpoints require `Authorization: Bearer <GATEWAY>`. The Responses endpoints also require the user, conversation, and message headers configured for the selected frontend.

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

# MCP (Streamable HTTP; enabled by server.EnableMCP)
POST /mcp/v1
```

The MCP endpoint accepts protocol version `2025-11-25` and implements `initialize`, `ping`, `tools/list`, `tools/call`, `notifications/initialized`, and `notifications/cancelled`. Registered tools include `GetTime`, `GetUsage`, and `WebSearch` when a web search provider is configured.

## Tool Execution

The gateway has three tool execution paths:

1. **Provider Native Tools** (`provider.<name>.NativeTools`) — Added to the upstream request and executed by the provider.
2. **Gateway Internal Tools** (`provider.<name>.EnableInternalTools`) — Function calls are intercepted from the stream, executed by the gateway, and sent back to the provider in a follow-up request. Available for OpenAI and Gemini.
3. **Built-in MCP Server** (`server.EnableMCP`) — Exposes registered tools through `POST /mcp/v1`. The MCP client manages the tool-call loop.

Configuration constraints:

- `server.EnableMCP` and `provider.<name>.EnableInternalTools` cannot be enabled at the same time.
- For a provider, `EnableInternalTools` and a non-empty `NativeTools` list are mutually exclusive.
- These settings do not disable client-supplied function tools or external MCP servers.

## Quick Start

### Docker Compose

The Compose file uses `ghcr.io/0xrightc/go-ai-gateway:latest`. Versioned tags (`v*`) publish multi-architecture images for `linux/amd64` and `linux/arm64`.

1. Copy `.env.example` to `.env` and set `GATEWAY`:

   ```bash
   cp .env.example .env
   ```

2. Generate the runtime configuration file. The command exits after writing the template; this is expected on first run:

   ```bash
   docker compose run --rm go-ai-gateway
   ```

3. Edit `runtime_config/settings_config.yaml` and enable the providers you use. Add the corresponding API keys to `.env`.

4. Start the service:

   ```bash
   docker compose up -d
   ```

The default listen address is `0.0.0.0:3330`. The configuration reference is in [`internal/configstore/templates/settings.yaml`](internal/configstore/templates/settings.yaml).

### Local Build

Requires Go 1.27 and a C compiler for SQLite (`CGO_ENABLED=1`).

```bash
cp .env.example .env
go mod download
go run .
```

On first run, the process writes `runtime_config/settings_config.yaml` if it does not exist, then exits. Edit the generated file and run the command again.

## Client Configuration

Select the frontend with `frontend.name` in `runtime_config/settings_config.yaml`.

- **LibreChat** — A reference configuration is available at [`docs/librechat.yaml`](docs/librechat.yaml). Update the gateway address and model names for your environment.
- **OpenWebUI** — Enable `ENABLE_FORWARD_USER_INFO_HEADERS=true` and forward `X-OpenWebUI-Task`, `X-OpenWebUI-Message-Id`, and `X-OpenWebUI-Parent-Message-Id`.

## Protocol Captures

Raw upstream requests, responses, SSE streams, and protocol notes are maintained in [0xRightc/llm-api-payloads](https://github.com/0xRightc/llm-api-payloads).

## License

[MIT](LICENSE)
