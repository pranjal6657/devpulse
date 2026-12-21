# DevPulse ⚡
### Observability, without the noise.

A self-hosted application monitoring platform that helps developers track application health, performance, logs, alerts, and incidents from one dashboard.

## Dashboard Preview

![DevPulse Overview](<img width="1867" height="978" alt="Screenshot 2026-12-20 190405" src="https://github.com/user-attachments/assets/a8c6eb15-c5bf-405b-b6e7-a4b4a41302b5" /><img width="1818" height="992" alt="Screenshot 2026-12-21 075301" src="https://github.com/user-attachments/assets/c634b425-1571-4f96-8ee2-f9fb681731a9" />
<img width="1878" height="980" alt="Screenshot 2026-12-20 190845" src="https://github.com/user-attachments/assets/98e53c05-c2d6-4f9e-a4bf-99f07f899b7d" />
<img width="1875" height="969" alt="Screenshot 2026-12-20 190428" src="https://github.com/user-attachments/assets/1d82ac0c-af9b-4e48-83c0-de86d50b4523" />
)

## ✨ Features

- **Application Monitoring** – Monitor application uptime and response times.
- **Live Dashboard** – View application health and performance.
- **Alerts** – Automatically detect application failures.
- **Incident Management** – Track failures, recovery, and incident timelines.
- **Log Explorer** – Collect and inspect application logs.
- **Metrics & Monitoring** – Visualize metrics using Prometheus and Grafana.
- **AI Incident Analysis** – Get troubleshooting suggestions for incidents.
- **Authentication** – Secure access to your workspace.

## 🛠️ Tech Stack

| Category | Technologies |
|---|---|
| Backend | Go, Chi |
| Frontend | HTML, CSS, JavaScript |
| Database | PostgreSQL |
| Monitoring | Prometheus, Grafana |
| Containers | Docker, Docker Compose |
| CI/CD | GitHub Actions |
| AI | Ollama, OpenAI-compatible APIs |

## 🏗️ Architecture

```text
       Applications
            |
       Health Checks
            |
       Go Backend
            |
       PostgreSQL
            |
    -------------------
    |        |        |
  Alerts   Logs    Incidents
    |
 Prometheus
    |
  Grafana

 Frontend Dashboard
       |
    Go API
```

## 🚀 Getting Started

**1. Clone the repository**

```bash
git clone https://github.com/pranjal6657/devpulse.git
cd devpulse
```

**2. Configure environment**

```bash
cp .env.example .env
```

Update the required environment variables.

**3. Start DevPulse**

```bash
docker compose up --build -d
```

**4. Open the application**

- Dashboard: http://localhost
- Prometheus: http://localhost:9090
- Grafana: http://localhost:3000

## 🔄 CI/CD

GitHub Actions automates:
- Backend testing and builds.
- Frontend validation.
- Docker configuration validation.
- Container image builds.

## 📌 Roadmap

- [ ] Terraform and AWS infrastructure.
- [ ] Automated cloud deployment.
- [ ] Advanced monitoring and SRE features.
- [ ] Improved incident intelligence.
- [ ] Production deployment and security hardening.

## 👨‍💻 Author

**Pranjal**

GitHub: [@pranjal6657](https://github.com/pranjal6657)

**Repository:** [DevPulse](https://github.com/pranjal6657/devpulse)

---

<p align="center">
  <strong>DevPulse — Know what happened. Understand why. Act faster.</strong>
</p>
