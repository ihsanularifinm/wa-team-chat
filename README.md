# wa-team-chat

WhatsApp Multi-Agent Support Gateway — Shared Inbox internal untuk tim
operasional 8 agen, dengan status _unread_ independen per-agen,
indikator "Dibalas oleh", dan typing indicator realtime.

## Tech Stack

| Layer    | Pilihan                                             |
| -------- | --------------------------------------------------- |
| Backend  | Go 1.22+, `chi`, `pgx/v5`, `golang-jwt/v5`          |
| WhatsApp | `go.mau.fi/whatsmeow` (multi-device)                |
| Database | PostgreSQL                                          |
| Realtime | `gorilla/websocket`                                 |
| Frontend | Next.js (App Router), TypeScript, Tailwind, Zustand |

## Roadmap

- [x] **Task 1** — Setup Go, DB schema, login JWT
- [ ] **Task 2** — Integrasi `whatsmeow` (QR, event handler)
- [ ] **Task 3** — WebSocket hub
- [ ] **Task 4** — Next.js dashboard

## Quick Start (Dev Workflow)

### 1. Database (sekali setup)

```powershell
docker run -d `
  --name wa-team-chat-postgres `
  -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=postgres `
  -e POSTGRES_DB=whatsapp_gateway `
  -p 5436:5432 `
  -v wa-team-chat-pgdata:/var/lib/postgresql/data `
  --restart=unless-stopped postgres:16-alpine
```

### 2. Backend (live reload)

```bash
cd backend
cp .env.example .env       # edit JWT_SECRET
go mod tidy
go install github.com/air-verse/air@latest   # sekali saja
air                                            # tiap dev
```

### 3. Frontend (dibuat di Task 4)

```bash
cd frontend
npm install
npm run dev
```

Detail lengkap backend: [`backend/README.md`](./backend/README.md).
