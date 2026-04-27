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

## Quick Start (Backend)

```bash
cd backend
cp .env.example .env       # edit DATABASE_URL & JWT_SECRET
go mod tidy
go run ./cmd/server
```

Detail lengkap: lihat [`backend/README.md`](./backend/README.md).
