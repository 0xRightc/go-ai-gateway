# Go AI Gateway

A personal, protocol-aware AI gateway written in Go 1.27, built primarily for OpenWebUI.

This is a ground-up rewrite of [AI Gateway (Python)](https://github.com/0xRightc/ai-gateway), not a line-by-line port. **All subsequent feature development is focused here**; the Python repository is retained as the original implementation and reference.

## Design

- **Native protocols first.** Keep provider-specific behavior in adapters instead of forcing everything through a generic OpenAI-compatible backend.
- **Responses-oriented.** Preserve stateful response semantics, streaming events, and tool-call context where the upstream protocol supports them.
- **Explicit orchestration.** Separate HTTP transport, provider runners, protocol adapters, ChatFlow, and local tool execution.
- **Small, inspectable runtime.** Standard-library HTTP server, Go iterators, JSON v2, YAML configuration, and SQLite.

## Implementation

- OpenAI Responses API routing, SSE interception, and streaming/non-streaming flows
- ChatFlow state machine for response completion, persistence, tool execution, and continuation
- Local function calling with argument decoding, tool result handling, and continuation requests
- Local/Remote tool-call coordination and temporary state caching for OpenWebUI
- Model discovery, regex filtering, TTL caching, and singleflight request deduplication
- Usage and response-state persistence with GORM + SQLite (WAL)
- Provider-specific configuration and error handling

## Status

**WIP — personal development project, not production-ready.**

OpenAI is the active conversation adapter. Local tool calls have been exercised end-to-end (time and usage queries). Mixed Local/Remote tool calls are implemented but **not yet integration-tested**. Other providers are represented in the configuration and architecture; their conversation adapters are not yet complete.

## Layout

```text
internal/
  apiclient/         HTTP transport
  appcontext/        Application initialization
  configstore/       YAML configuration
  database/          SQLite persistence
  models/            Model discovery and cache
  provider/          Provider definitions
  routers/           HTTP endpoints and request handling
  schemas/           Shared DTOs and state
  services/
    chatflow/        Conversation orchestration
    openaiAdapter/   OpenAI protocol adapter
    providerRunner/  Provider response streams
  toolscore/         Local tool registry and execution
runtime_config/      Runtime YAML files
servicesCache/       Temporary tool-call state
main.go
```

## Development

Requires **Go 1.27** and a working C toolchain for the SQLite CGO driver.

```bash
go mod download
go run .
```

The HTTP server currently listens on `0.0.0.0:3330`. Available routes:

```text
GET  /openai/v1/models
POST /openai/v1/responses
```

Requests require a gateway bearer token. Conversation requests also depend on OpenWebUI forwarding its user, chat, and message headers. Configuration lives under `runtime_config/`; credentials are supplied through the application environment.

---

Built by Rightc.
