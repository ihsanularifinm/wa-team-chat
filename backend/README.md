# wa-team-chat — Backend (Go)

Backend Golang untuk **Shared Inbox WhatsApp** dengan dukungan multi-agen.
Stack: Go 1.22+, PostgreSQL (`pgx/v5`), `chi` router, `golang-jwt/v5`, `bcrypt`.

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

### 1. PostgreSQL via Docker

Database container dijalankan terpisah (host port `5436` agar tidak konflik
dengan project lain yang pakai port 5432–5435):

```powershell
docker run -d `
  --name wa-team-chat-postgres `
  -e POSTGRES_USER=postgres `
  -e POSTGRES_PASSWORD=postgres `
  -e POSTGRES_DB=whatsapp_gateway `
  -p 5436:5432 `
  -v wa-team-chat-pgdata:/var/lib/postgresql/data `
  --restart=unless-stopped `
  postgres:16-alpine
```

Verifikasi: `docker exec wa-team-chat-postgres pg_isready -U postgres`.

### 2. Konfigurasi `.env`

```bash
cp .env.example .env
# edit JWT_SECRET (minimal 32 karakter random)
```

### 3. Install dependency

```bash
go mod tidy
```

### 4. Jalankan server (live reload via `air`)

```bash
# Install sekali:
go install github.com/air-verse/air@latest

# Jalankan dari folder backend/
air
```

Atau tanpa live reload:

```bash
go run ./cmd/server
```

Pertama kali running:

- Skema dimigrasi otomatis (`schema_migrations` mencatat versi).
- Akun admin awal otomatis dibuat dari `SEED_ADMIN_*` di `.env`.

## Endpoint Task 1

| Method | Path              | Auth | Deskripsi              |
| ------ | ----------------- | :--: | ---------------------- |
| GET    | `/healthz`        |  -   | Liveness check         |
| POST   | `/api/auth/login` |  -   | Login agen, return JWT |
| GET    | `/api/auth/me`    | JWT  | Profil agen yang login |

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
