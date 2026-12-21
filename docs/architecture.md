# DevPulse architecture

```mermaid
flowchart LR
  U[Browser] -->|HTTP| N[Nginx<br/>static pages + /api proxy]
  N -->|/api| B[Go backend]
  B --> P[(PostgreSQL)]
  B -->|HTTP GET checks| T[Monitored apps]
  B -->|webhook| S[Slack / Discord]
  B -.->|optional| L[AI provider<br/>Ollama / OpenAI-compatible]
  PR[Prometheus] -->|scrape /metrics| B
  G[Grafana] --> PR
```

## Monitoring flow
1. The worker (`internal/app/monitor.go`) finds apps whose check is due and requests each URL.
2. `classify` turns the result into UP, DEGRADED or DOWN.
3. `react` opens or resolves alerts and incidents. Unique partial indexes in the database guarantee one active alert per problem and one open incident per app, even if two checks race.
4. New alerts and recoveries are sent to the webhook, and incident events form the timeline.

## Code layout (`backend/`)
| Path | Responsibility |
|---|---|
| `cmd/devpulse` | Entry point only |
| `internal/app` | HTTP API, auth, monitoring worker, settings |
| `internal/security` | Password hashing, tokens (no external dependencies) |
| `internal/ai` | AI helper: provider interface, rules, redaction |
| `internal/migrate` + `migrations/` | Versioned SQL, applied once each in order |

## Security model
- Public registration creates a private workspace. Apps are owned by a user; checks, alerts, incidents and analyses are scoped through their owning app. Logs and settings are also user-scoped. Existing records are assigned to the bootstrap admin during startup migration. Registered workspaces can monitor public endpoints only; only the bootstrap admin can test the server webhook and use the server-level log ingestion key.
- Passwords: PBKDF2-HMAC-SHA256, 600,000 iterations, unique salt. Login takes the same time for unknown users.
- Sessions: random 256-bit token in an HttpOnly, SameSite=Strict cookie. Only its SHA-256 hash is stored.
- CSRF: SameSite cookie plus a required custom header on every changing request.
- Lockout: 5 wrong passwords lock the account for 15 minutes. Login is also limited to 10 requests per minute per IP.
- Log ingestion uses a separate `INGEST_KEY`, so services never hold a user session. This server-level key writes only to the bootstrap admin workspace.
- Health checks block link-local and (in production) private addresses (SSRF). Request bodies are capped at 64 KB.
- AI prompts contain only incident data with secrets redacted, never full URLs, and AI output is always labelled a suggestion.
- PostgreSQL is not published. Prometheus and Grafana listen on localhost only.
