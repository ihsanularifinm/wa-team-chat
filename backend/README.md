# wa-team-chat — Backend (Go)

Backend Golang untuk **Shared Inbox WhatsApp** dengan dukungan multi-agen.

Stack: Go 1.22+, PostgreSQL (`pgx/v5`), `whatsmeow`, `chi` router, `golang-jwt/v5`, `bcrypt`.

## Struktur Folder (Clean Architecture)

```
backend/
├── cmd/
│   └── server/main.go              # entry point
├── internal/
│   ├── config/                     # env loader
│   ├── database/                   # pgx pool + migration runner
│   ├── domain/                     # entitas (User, Contact, Message)
│   ├── repository/                 # akses data postgres
│   ├── usecase/                    # business logic (AuthUseCase, ...)
│   └── delivery/
│       ├── http/                   # REST handler, router, middleware
│       └── ws/                     # WebSocket hub (Task 3)
├── pkg/
│   ├── hash/                       # bcrypt helper
│   └── jwt/                        # JWT manager
├── migrations/                     # SQL migration files
└── .env.example
```

## Persiapan

### 1. PostgreSQL

Jalankan dari **root project** (`wa-team-chat/`):

```bash
docker compose up -d
```

Default port 5432. Kalau bentrok, edit `POSTGRES_PORT` di root `.env`
(misal `5436`) lalu sesuaikan `DATABASE_URL` di sini.

### 2. Konfigurasi `.env`

```bash
cp .env.example .env
# edit JWT_SECRET dan port DATABASE_URL kalau perlu
```

### 3. Install dependency

```bash
go mod tidy
```

### 4. Jalankan server (live reload via `air`)

```bash
go install github.com/air-verse/air@latest   # sekali saja
air
```

Tanpa live reload:

```bash
go run ./cmd/server
```

Pertama kali running:

- Skema dimigrasi otomatis (`schema_migrations` mencatat versi).
- Akun admin awal otomatis dibuat dari `SEED_ADMIN_*` di `.env`.

## Endpoint API

### Task 1 — Auth

| Method | Path              | Auth | Deskripsi              |
| ------ | ----------------- | :--: | ---------------------- |
| GET    | `/healthz`        |  -   | Liveness check         |
| POST   | `/api/auth/login` |  -   | Login agen, return JWT |
| GET    | `/api/auth/me`    | JWT  | Profil agen yang login |

### Task 2 — WhatsApp & Inbox

| Method | Path                           |    Auth     | Deskripsi                                                    |
| ------ | ------------------------------ | :---------: | ------------------------------------------------------------ |
| POST   | `/api/whatsapp/connect`        | JWT + admin | Mulai/reconnect session whatsmeow                            |
| GET    | `/api/whatsapp/qr`             | JWT + admin | Ambil QR string + PNG (data URI)                             |
| GET    | `/api/whatsapp/status`         |     JWT     | State koneksi (`disconnected`/`qr`/`connecting`/`connected`) |
| POST   | `/api/whatsapp/logout`         | JWT + admin | Clear session (perlu scan QR ulang)                          |
| GET    | `/api/contacts?limit=&offset=` |     JWT     | List contact (paginated)                                     |
| GET    | `/api/contacts/{id}/messages`  |     JWT     | List message dari contact                                    |
| POST   | `/api/messages/{id}/read`      |     JWT     | Tandai sudah dibaca oleh agen yang login                     |
| GET    | `/api/media/{date}/{file}`     |     JWT     | Akses file media (image/audio/video/doc)                     |

### Task 3 — Realtime + Send Reply

| Method | Path                          |        Auth         | Deskripsi                                                      |
| ------ | ----------------------------- | :-----------------: | -------------------------------------------------------------- |
| GET    | `/api/ws?token=<jwt>`         | JWT via query param | Upgrade ke WebSocket, subscribe ke event broadcast             |
| POST   | `/api/contacts/{id}/messages` |         JWT         | Kirim text reply (body `{"text":"...", "quoted_id":"<uuid>"}`) |
| POST   | `/api/contacts/{id}/media`    |         JWT         | Kirim media (multipart: `file`, `caption`, `quoted_id`)        |
| POST   | `/api/contacts/{id}/typing`   |         JWT         | Kirim typing indicator (body `{"composing":true}`)             |
| POST   | `/api/contacts/{id}/read-all` |         JWT         | Tandai semua incoming msg dari contact sudah dibaca            |

**WebSocket events** (server → client, format `{"type":"...","data":{...}}`):

| Event                 | Payload                                                                 |
| --------------------- | ----------------------------------------------------------------------- |
| `qr`                  | `{qr, qr_png}` saat ada QR baru                                         |
| `wa_connected`        | Snapshot `Status` saat sukses login                                     |
| `wa_disconnected`     | (no data) saat koneksi terputus                                         |
| `wa_logged_out`       | (no data) saat session di-clear                                         |
| `message_in`          | `{message, contact}` pesan masuk dari klien                             |
| `message_out`         | `{message, contact}` reply terkirim oleh agen lain                      |
| `history_synced`      | `{type, imported, skipped}` saat batch history sync selesai             |
| `read_receipt`        | `{contact_id, agent_id, message_ids}` saat agent mark read              |
| `chat_presence`       | `{jid, state, media}` kontak sedang `composing` / `paused`              |
| `presence`            | `{jid, unavailable, last_seen?}` kontak online/offline                  |
| `delivery_status`     | `{message_ids, status, timestamp}` ack untuk pesan outgoing             |
| `contact_assigned`    | `{contact_id, assigned_agent_id, assigned_at, by}` claim/release/admin  |
| `tag_changed`         | `{action:"create"\|"delete", tag\|tag_id}` tag global CRUD              |
| `contact_tag_changed` | `{contact_id, tag_id, action:"attach"\|"detach"}` tag attached/detached |

**Group chat support:** Backend menerima dan mengirim pesan group. Saat menerima, `messages.participant_jid` diisi dengan JID member yang mengirim. Frontend bisa menggunakan `contacts.is_group` untuk membedakan UI grup vs DM. `messages.delivery_status` (`sent` / `delivered` / `read` / `played` / `failed`) di-update otomatis lewat `events.Receipt` dari WhatsApp.

**Quoted reply:** Pesan masuk dengan `ContextInfo.QuotedMessage` otomatis di-resolve ke `messages.quoted_id` (lookup via `wa_message_id`). Saat agent mengirim reply, body request bisa menyertakan `quoted_id` (UUID internal pesan) — backend akan membangun `ContextInfo` yang sesuai. `ListByContact` melakukan `LEFT JOIN` sehingga setiap pesan reply membawa preview snippet (`quoted_content`, `quoted_message_type`, `quoted_is_from_me`) tanpa fetch tambahan.

**Avatar & last_seen:** Saat kontak baru pertama kali muncul (atau avatar masih NULL), backend menjalankan goroutine async untuk:

1. Resolve URL via `client.GetProfilePictureInfo` — fallback gracefully untuk privacy locked / no photo
2. Download bytes via HTTP GET
3. Save ke `uploads/yyyy-mm-dd/avatar_{contactID}.{ext}` lewat `MediaDownloader.SaveBytes`
4. Update `contacts.avatar_url` ke public URL (`/api/media/...`)

`contacts.last_seen_at` di-update di tiga titik:

- Setiap incoming message: `last_seen_at = evt.Info.Timestamp`
- Presence event `unavailable=false`: `last_seen_at = NOW()`
- Presence event `unavailable=true` dengan `LastSeen`: pakai timestamp event

Repository menggunakan logic anti-downgrade (`WHERE last_seen_at < $2`) supaya event presence yang datang out-of-order tidak mengembalikan timestamp ke nilai lebih lama.

**Agent assignment:** Setiap kontak punya `assigned_agent_id` (FK ke `users.id`, nullable). Workflow:

- Inbox umum: kontak dengan `assigned_agent_id = NULL` (belum di-claim siapa-siapa)
- Claim self: agent panggil `POST /api/contacts/:id/claim` → `assigned_agent_id = agent.id`, `assigned_at = NOW()`
- Release: agent panggil `POST /api/contacts/:id/release` (hanya boleh kalau dia yang pegang)
- Admin reassign: `POST /api/contacts/:id/assign` body `{agent_id: <uuid|null>}` (admin role required untuk reassign ke agent lain)

Frontend bisa filter list dengan `?filter=mine|unassigned|all`. Setiap response contact membawa `unread_count_for_me` (computed: jumlah pesan incoming dengan `agent_id` belum ada di `messages.read_by[]`). Saat agent panggil `mark-as-read`, broadcast `read_receipt` membuat semua client UI auto-decrement badge.

Authorization rules untuk `/assign`:

- **Admin** boleh assign ke siapa saja atau unassign.
- **Agent** hanya boleh: (a) claim self, (b) release kontak yang sedang dia pegang. Selain itu → `403 Forbidden`.

**Tags (labels):** Setiap kontak dapat memiliki banyak tag (M:N via `contact_tags`). Tag global (mis. `VIP`, `Sales`, `Bug Report`) di-CRUD oleh admin saja, tapi **semua agent boleh attach/detach** ke kontak. UI bisa menampilkan label berwarna di sidebar dan filter list dengan `?tags=VIP,Sales` (intersect — kontak harus punya **semua** tag yang di-list). Search `?q=<text>` melakukan case-insensitive substring match di `name`, `push_name`, `phone`, `jid`. `tags` & `q` dapat di-kombinasi dengan `filter=mine|unassigned|all` untuk advanced query (mis. `filter=mine&tags=VIP&q=628`).

Tag detail di-hydrate ke response:

- `GET /api/contacts/:id` → `tags: [{id, name, color, created_at}, ...]`
- `GET /api/contacts` (list) → tag IDs **tidak** di-include otomatis (mahal); frontend dapat panggil `GET /api/tags` sekali lalu join lokal kalau perlu.

### Contoh Request

**Login:**

```bash
curl -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"admin123"}'
```

## Skema Database (Task 1)

- `users` — agen support, dengan `password_hash` bcrypt.
- `contacts` — klien WhatsApp (akan diisi Task 2).
- `messages` — pesan inbound/outbound dengan field penting:
  - `sender_id UUID` — UUID agen pengirim balasan (NULL untuk pesan dari klien).
  - `read_by TEXT[]` — daftar UUID agen yang sudah membaca pesan.
