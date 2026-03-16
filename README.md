# 🚀 LLM Gateway

A production-grade proxy that sits between your application and LLM providers (Groq, Gemini, Ollama). Built in Go for high performance and concurrency.

## Why?

Every company using LLMs in production faces these problems:
- **Multiple providers** → different APIs, different formats, hard to switch
- **Runaway costs** → no visibility into how much each team/feature spends
- **Zero observability** → "the AI is slow" but you can't prove it
- **No caching** → paying twice for the same question
- **No rate limiting** → one rogue script can burn your entire quota

This gateway solves all of them.

## Features

| Feature | What it does |
|---|---|
| 🔐 **API Key Auth** | Validate keys, assign tiers (free/paid/enterprise) |
| 🚦 **Rate Limiting** | Redis-backed per-key limits (10/min free, 1000/min paid) |
| ⚡ **Response Caching** | SHA-256 hash of prompt → cached in Redis (30-50% hit rate) |
| 🔄 **Fallback Routing** | Groq → Gemini → Ollama with automatic failover |
| 💰 **Cost Tracking** | Per-request cost calculation stored in PostgreSQL |
| 📊 **Observability** | Prometheus metrics + Grafana-ready `/metrics` endpoint |

## Architecture

```
┌──────────┐     ┌──────────────────────────────────────────────────────┐
│  Client   │────▶│                   LLM Gateway                       │
│  (your    │     │  ┌──────┐  ┌──────────┐  ┌─────────────────┐       │
│   app)    │     │  │ Auth │─▶│Rate Limit│─▶│    Handler      │       │
└──────────┘     │  └──────┘  └──────────┘  │  ┌───────────┐  │       │
                  │                           │  │   Cache   │  │       │
                  │                           │  │  (Redis)  │  │       │
                  │                           │  └─────┬─────┘  │       │
                  │                           │        │ miss    │       │
                  │                           │  ┌─────▼─────┐  │       │
                  │                           │  │  Router    │  │       │
                  │                           │  │ (fallback) │  │       │
                  │                           │  └─────┬─────┘  │       │
                  │                           └────────┼────────┘       │
                  │                    ┌───────────────┼───────────┐    │
                  │                    ▼               ▼           ▼    │
                  │              ┌──────────┐   ┌──────────┐ ┌───────┐ │
                  │              │   Groq   │   │  Gemini  │ │Ollama │ │
                  │              └──────────┘   └──────────┘ └───────┘ │
                  └──────────────────────────────────────────────────────┘
```

## Quick Start

### Prerequisites
- Go 1.23+
- Docker & Docker Compose
- (Optional) Groq/Gemini API keys

### 1. Clone and configure

```bash
git clone https://github.com/praiseson/llm-gateway.git
cd llm-gateway

# Edit config with your API keys
vim config/config.yaml
```

### 2. Start infrastructure

```bash
# Start Redis + PostgreSQL
docker compose up -d redis postgres

# Or start everything (including the gateway)
docker compose up -d
```

### 3. Run the gateway

```bash
# Option A: Run directly
go run ./cmd/gateway/

# Option B: Build and run
go build -o gateway ./cmd/gateway/
./gateway

# Option C: Docker
docker compose up gateway
```

### 4. Test it

```bash
# Health check
curl http://localhost:8080/health | jq

# Chat completion (with free tier key)
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer test-key-free" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-3.3-70b-versatile",
    "messages": [
      {"role": "user", "content": "What is Go programming language?"}
    ]
  }' | jq

# Check usage stats
curl http://localhost:8080/v1/usage?days=7 \
  -H "Authorization: Bearer test-key-free" | jq

# Prometheus metrics
curl http://localhost:8080/metrics
```

## API Reference

### POST `/v1/chat/completions`
OpenAI-compatible chat completion endpoint.

**Headers:**
- `Authorization: Bearer <api-key>` (required)
- `Content-Type: application/json`

**Request Body:**
```json
{
  "model": "llama-3.3-70b-versatile",
  "messages": [
    {"role": "system", "content": "You are a helpful assistant."},
    {"role": "user", "content": "Hello!"}
  ],
  "temperature": 0.7,
  "max_tokens": 1024
}
```

**Response Headers:**
- `X-Cache: HIT` or `X-Cache: MISS`
- `X-Provider: groq` (which provider handled it)
- `X-Cost-USD: 0.000123` (cost of this request)

### GET `/health`
Returns provider health status and available models.

### GET `/metrics`
Prometheus metrics endpoint.

### GET `/v1/usage?days=7`
Returns usage summary for the authenticated API key.

## Project Structure

```
llm-gateway/
├── cmd/gateway/main.go          ← Entry point, HTTP server, middleware chain
├── internal/
│   ├── auth/middleware.go       ← API key validation middleware
│   ├── ratelimit/limiter.go     ← Redis-backed rate limiting
│   ├── cache/redis.go           ← Prompt hashing + Redis caching
│   ├── providers/
│   │   ├── provider.go          ← Common interface + types
│   │   ├── groq.go              ← Groq API client
│   │   ├── gemini.go            ← Gemini API client (with format translation)
│   │   └── ollama.go            ← Ollama local client
│   ├── router/router.go         ← Fallback routing logic
│   ├── cost/tracker.go          ← Token pricing + PostgreSQL logging
│   └── metrics/prometheus.go    ← Prometheus counters/histograms
├── config/config.yaml           ← All configuration in one place
├── docker-compose.yml           ← Redis + Postgres + Gateway
├── Dockerfile                   ← Multi-stage build
└── README.md                    ← You are here
```

## Configuration

All settings are in `config/config.yaml`. You can override any value with environment variables:

| Config Key | Env Variable | Default |
|---|---|---|
| `server.port` | `SERVER_PORT` | `8080` |
| `redis.addr` | `REDIS_ADDR` | `localhost:6379` |
| `postgres.dsn` | `POSTGRES_DSN` | see config.yaml |
| `cache.ttl` | `CACHE_TTL` | `1h` |

## Tech Stack

| Component | Technology | Why |
|---|---|---|
| Language | Go 1.23 | Goroutines for easy concurrency |
| HTTP Router | Chi | Lightweight, middleware support |
| Cache/Rate Limit | Redis | Shared state, sub-ms latency |
| Cost Storage | PostgreSQL | SQL analytics, reliable |
| Metrics | Prometheus | Industry standard monitoring |
| Config | Viper | YAML + env var support |
| Containers | Docker Compose | One-command infrastructure |

## License

MIT
