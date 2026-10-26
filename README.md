# Go AI Gateway

基于 Go 开发的多 Provider AI Gateway，主要面向 OpenWebUI，优先适配各 AI Provider 的原生协议。

本项目基于原有 **Python AI-GATEWAY** 的架构设计与开发经验重新实现，并非简单的代码翻译，而是一次面向 Go 语言特性、并发模型及工程结构的重构。

> **当前状态：Work in Progress（WIP）**
>
> 项目仍处于早期开发阶段，暂不具备完整的 Gateway 服务能力。

## 项目定位

延续 Python 版本的核心设计理念：

- **Native Protocol First**：优先使用各 Provider 原生 API，而非统一套用 OpenAI Compatible。
- **Responses-Oriented**：以现代 Responses 风格交互语义为主要设计方向。
- **OpenWebUI Integration**：围绕 OpenWebUI 的模型、消息、工具及上下文机制进行适配。
- **Provider Independence**：保留不同 Provider 的原生特性，在适配层处理协议差异。
- **Keep It Simple**：减少不必要的抽象，优先保持代码结构清晰、易于维护。

## 当前开发进度

| 模块 | 状态 |
|---|---|
| 应用初始化与配置加载 | 🟡 基础实现 |
| Provider 注册与管理 | 🟡 基础实现 |
| HTTP API Client | 🟡 基础实现 |
| Provider 错误处理 | 🟡 基础实现 |
| Models Schema / JSON 解析 | ✅ 已实现 |
| Models 正则过滤 | ✅ 已实现 |
| Models TTL 缓存 | ✅ 已实现 |
| Singleflight 并发请求去重 | ✅ 已实现 |
| Models HTTP Router | 🟡 开发中 |
| Conversation / Streaming | ⏳ 待开发 |
| Function Calling / Tool Runtime | ⏳ 待开发 |
| Provider State / 上下文管理 | ⏳ 待开发 |
| 数据持久化与 Usage 统计 | ⏳ 待开发 |
| Docker 部署 | ⏳ 待开发 |

当前主要围绕 **Models API** 完善基础调用链，随后逐步实现各 Provider 的 Conversation Runtime。

## 项目结构

```text
go-ai-gateway/
├── internal/
│   ├── apiclient/       # HTTP Client 与请求错误处理
│   ├── appcontext/      # 应用上下文及初始化
│   ├── database/        # 配置结构与模板管理
│   ├── exceptions/      # 统一异常定义
│   ├── infra/           # 日志等基础设施
│   ├── models/          # 模型解析、过滤与缓存
│   ├── provider/        # Provider 定义
│   ├── routers/         # HTTP 路由
│   └── schemas/         # 通用请求结构
├── runtime_config/      # YAML 运行配置
├── main.go
├── go.mod
└── go.sum
```

## 与 Python 版本的关系

Python AI-GATEWAY 是本项目的前身，已实现多 Provider 接入、Streaming、Function Calling、Tool Runtime 及 OpenWebUI 适配等核心能力。

Go 版本将继承其经过验证的设计思路，同时重新评估模块划分、并发控制、协议适配与运行时管理。

后续计划逐步将主要开发工作转向 Go 版本，Python 版本则以维护、修复及必要的兼容性更新为主。

该计划可能根据实际开发进度调整。

---

**Development by Rightc**

*2026-10*