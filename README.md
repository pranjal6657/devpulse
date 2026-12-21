# DevPulse

Observability and incident monitoring: register apps, get automatic uptime checks, alerts, incidents with timelines, searchable logs, Prometheus and Grafana metrics, and an AI helper that suggests likely causes.

## Run it (Windows PowerShell, from this folder; Docker Desktop must be running)
```powershell
copy .env.example .env      # then set DB_PASSWORD, GRAFANA_PASSWORD, ADMIN_EMAIL and ADMIN_PASSWORD
docker compose up --build
```
| What | Where |
|---|---|
| Landing page | http://localhost |
| Sign in | http://localhost/login.html |
| Prometheus / Grafana (this machine only) | http://localhost:9090 / http://localhost:3000 |

**First login:** use `ADMIN_EMAIL` and your `ADMIN_PASSWORD`. If `ADMIN_PASSWORD` is empty, a password is generated once and printed in the backend logs. Change it in Settings. Existing installations must set `ADMIN_EMAIL` for the configured `ADMIN_USERNAME`; startup assigns it to that account. New users can select **Create account** to register with a username, email and password. Each account gets an isolated workspace; existing monitoring data remains in the configured admin account's workspace.

**Password recovery:** configure `PUBLIC_URL` as the site's HTTPS base URL and set `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, and `SMTP_FROM` in `.env`. HTTP is accepted only for localhost or loopback addresses during local development. DevPulse requires SMTP STARTTLS. Without SMTP configuration, email sign-in still works, but password recovery is unavailable.

A demo service is added on first start. It cycles healthy, slow, then failing every minute, so within about 3 minutes you see alerts, an incident opening and resolving, and can click **Analyse with AI** on the incident.

## Project layout
```
backend/     Go API (cmd/, internal/app, internal/ai, internal/security, internal/migrate, migrations/)
frontend/    landing page, login, dashboard (plain HTML/CSS/JS, served by Nginx)
monitoring/  Prometheus config and the Grafana dashboard
scripts/     backup.ps1, restore.ps1
docs/        architecture and security notes
.github/     CI pipeline
```

## AI helper
Works out of the box with built-in rules (no key, no network). For a real model set in `.env`:
- Local and free: `AI_PROVIDER=ollama`, `AI_BASE_URL=http://host.docker.internal:11434`, `AI_MODEL=llama3.2`
- Any OpenAI-compatible API: `AI_PROVIDER=openai`, `AI_BASE_URL`, `AI_MODEL`, `AI_API_KEY`

Only the app name, the host name (no path or query), error messages and short log lines are sent, with passwords, tokens and keys redacted. If the provider fails, the rule-based answer is shown. Output is a suggestion, never a diagnosis.

## Sending logs from your services
Set `INGEST_KEY` in `.env`, then:
```
curl -X POST http://localhost/api/ingest/logs -H "X-API-Key: YOUR_KEY" -H "Content-Type: application/json" -d "{\"level\":\"ERROR\",\"message\":\"payment failed\"}"
```

## Before deploying
1. Strong `DB_PASSWORD`, `GRAFANA_PASSWORD`, `ADMIN_PASSWORD`; set the real `ADMIN_EMAIL`. Never commit `.env`.
2. `SEED_DEMO=false`, `ALLOW_PRIVATE_TARGETS=false`, and `COOKIE_SECURE=true` once HTTPS is in place.
3. Put HTTPS in front (Caddy, Certbot or a load balancer). Open only ports 80 and 443. Use an SSH tunnel for Grafana and Prometheus.
4. Back up: `.\scripts\backup.ps1` (restore with `.\scripts\restore.ps1 FILE`).

## Tests
`cd backend && go test ./...` covers password hashing, the AI helper (including secret redaction and fallback), status rules, validation, the SSRF guard and rate limiting. CI runs format, vet, tests and a Docker build on every push.

## API summary
Create an account with `POST /api/auth/register`; sign in with `POST /api/auth/login` using an email address. The session cookie is then sent automatically. Password recovery uses `POST /api/auth/forgot-password` and `POST /api/auth/reset-password`. Changing requests need the header `X-Requested-With: devpulse`.
`/api/auth/{register,login,logout,me,password,forgot-password,reset-password}`, `/api/summary`, `/api/apps` (+`/{id}`, `/{id}/check`), `/api/alerts`, `/api/incidents` (+`/{id}/analyze`), `/api/logs`, `/api/settings`, and `POST /api/ingest/logs` with `X-API-Key`. The server-level ingestion key writes only to the bootstrap admin workspace.
