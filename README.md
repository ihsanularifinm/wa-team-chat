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
- [x] **Task 2** — Integrasi `whatsmeow` (QR, event handler, media download, admin endpoints)
- [x] **Task 3** — WebSocket hub (qr/connected/message_in/message_out) + send text reply
- [x] **Polish backend** — history sync import, auto mark-as-read, typing indicator + presence
- [x] **Backend extension** — group chat support, delivery/read receipt outgoing (sent → delivered → read)
- [x] **Send media** — agent kirim image/audio/video/document via multipart upload + `client.Upload`
- [x] **Quoted reply** — parse `ContextInfo.QuotedMessage` saat receive; build ContextInfo saat send (text & media)
- [x] **Avatar + last_seen** — async fetch profile picture via `GetProfilePictureInfo`; update `last_seen_at` dari incoming message + presence event
- [x] **Agent assignment + per-agent unread** — `contacts.assigned_agent_id`, claim/release/assign, `unread_count_for_me` computed
- [x] **Tags + search** — `tags` + `contact_tags` M:N, attach/detach, search `?q=`, filter `?tags=name1,name2`
- [x] **Task 4** — Next.js dashboard (Next 14 + Tailwind + Zustand): `/login`, `/chat` (sidebar 3-tab + search + tag filter chips + chat panel ala WA Web), `/admin` (QR + tag CRUD)

## Quick Start (Dev Workflow)

### 1. Database — Docker Compose

```bash
cp .env.example .env
# Default POSTGRES_PORT=5432. Override jika port 5432 sudah dipakai:
# (di .env)  POSTGRES_PORT=5436

docker compose up -d
docker compose ps           # cek status "healthy"
```

### 2. Backend (live reload via `air`)

```bash
cd backend
cp .env.example .env
# Sesuaikan DATABASE_URL port dengan POSTGRES_PORT di root .env.
go mod tidy
go install github.com/air-verse/air@latest   # sekali saja
air
```

### 3. Frontend (Task 4)

```bash
cd frontend
pnpm install
pnpm dev
```

Detail backend: [`backend/README.md`](./backend/README.md).

## API kompatibel WAHA (opsional)

Backend bisa dipasang sebagai provider "WAHA (server sendiri)" di aplikasi lain, memakai nomor WhatsApp yang sama dengan inbox tim. Pesan yang dikirim aplikasi lain tetap tercatat di inbox dengan label pengirim "API".

Aktifkan dengan mengisi `WAHA_API_KEY` (minimal 16 karakter) di `backend/.env`. Backend lalu membuka listener kedua mulai port `3000` (naik satu bila terpakai; alamat persisnya tampil di log `[waha]`). Arahkan domain WAHA (wajib https bila diakses dari internet) ke port itu lewat reverse proxy.

Isian di aplikasi klien:

| Isian | Nilai |
| --- | --- |
| Alamat server WAHA | domain https yang diarahkan ke listener WAHA |
| API Key | nilai `WAHA_API_KEY` |
| Nama sesi | kosongkan atau `default` (sesuai `WAHA_SESSION_NAME`) |

Endpoint yang didukung: `GET /api/sessions`, `GET|PUT|DELETE /api/sessions/{sesi}`, `POST /api/sessions` serta `/start`, `/stop`, `/restart`, `/logout`, `GET /api/sessions/{sesi}/me`, `GET /api/{sesi}/auth/qr` (`?format=raw` atau `Accept: application/json`), `POST /api/sendText`, `/api/sendImage`, `/api/sendFile`, `/api/sendVideo`, `/api/sendVoice`, `/api/sendSeen`, `/api/startTyping`, `/api/stopTyping`, `GET /api/contacts/check-exists`, `GET /api/server/version`, `/ping`, `/health`.

Webhook (`message`, `message.any`, `message.ack`, `session.status`) dikirim ke `WHATSAPP_HOOK_URL` atau ke `config.webhooks` yang diset klien lewat `POST/PUT /api/sessions`. Kiriman API dibatasi `WAHA_SEND_PER_MINUTE` dengan jeda acak antarpesan. Daftar env lengkap di [`backend/.env.example`](./backend/.env.example); keputusan desain di [ADR 0001](./docs/adr/0001-api-kompatibel-waha.md).

### Rute grup

Di **Admin → Rute Grup**, admin bisa mengatur pesan dari aplikasi lain supaya **dialihkan ke grup** (nomor alias → grup) atau **disalin ke grup pemantau** (berdasarkan nomor dan/atau kata dalam pesan), dengan opsi menyembunyikan data pribadi. Aplikasi pengirim tidak tahu pesannya dialihkan. Setiap pengalihan dan perubahan aturan tercatat. Detail di [ADR 0002](./docs/adr/0002-rute-grup.md).
