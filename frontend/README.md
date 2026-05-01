# WA Team Chat — Frontend

Next.js 14 (App Router) + TypeScript + Tailwind + Zustand. Konsumsi REST + WebSocket dari Go backend.

## Quick start

```bash
# Pertama kali
cp .env.local.example .env.local      # edit kalau backend tidak di localhost:8080
npm install

# Dev (port 3000, auto-reload)
npm run dev

# Production build
npm run build
npm start
```

Buka **http://localhost:3000** → akan auto-redirect ke `/login`.

Default kredensial dev (dari backend seed admin): `admin / admin123`.

## Struktur

```
app/
├─ layout.tsx           Root layout
├─ page.tsx             "/" → redirect /login or /chat
├─ login/page.tsx       Login form
├─ chat/page.tsx        Main inbox UI (Sidebar + ChatPanel)
└─ admin/page.tsx       QR connect + Tag manager (admin-only)

components/
├─ ui/                  Button, Input, Avatar, Badge (shadcn-style)
├─ chat/                Sidebar, ContactItem, ChatPanel, MessageBubble,
│                       MessageInput, TypingIndicator, TagPills
└─ admin/               QRPanel, TagManager

lib/
├─ api.ts               REST wrapper (fetch + Authorization header inject)
├─ ws.ts                WebSocket manager dengan auto-reconnect
├─ utils.ts             cn(), initialsOf(), jidToPhone()
└─ time.ts              formatChatTime(), formatRelative()

stores/
├─ auth.ts              JWT + user (persist ke localStorage)
├─ contacts.ts          byId + order + filter/search/tagFilter + activeId
├─ messages.ts          byContact map + delivery / read updates
├─ tags.ts              global tag cache
└─ ws.ts                WSManager singleton + dispatch ke stores lain

types/
└─ api.ts               Mirror semua JSON dari backend domain.go
```

## Fitur yang sudah jalan

### Login (`/login`)
- Form username/password → `POST /api/auth/login`
- Token disimpan ke `localStorage` via Zustand persist
- Auto-redirect ke `/chat` kalau sudah ada token

### Chat (`/chat`)
- **Sidebar**:
  - Avatar agent + role + tombol Settings (admin) / Logout
  - Search bar (debounce 350ms) → `?q=`
  - 3 tab: **Saya** | **Belum di-claim** | **Semua** → `?filter=`
  - Tag filter chips (multi-select intersect) → `?tags=`
  - List kontak: avatar, nama, last_seen, unread badge, group icon, tag pills
- **Chat panel**:
  - Header: avatar + nama + last_seen / typing indicator + Claim/Release button + Tag dropdown
  - Tag pills row di bawah header
  - Messages bubble: in/out, delivery icon (pending/sent/delivered/read), quoted reply preview, media preview (image/video/audio/document)
  - Double-click message → reply
  - Input: textarea + paperclip (image/video/audio/document upload) + Send
  - Auto typing indicator (3s idle → paused)
  - Auto mark-as-read saat buka contact
- **WS handling**: 13 event types ter-dispatch ke stores; sidebar & chat update realtime

### Admin (`/admin`) — admin role only
- **QRPanel**:
  - Status koneksi WhatsApp (poll 5s + WS-driven)
  - Tombol Connect → `POST /api/whatsapp/connect`
  - QR PNG ditampilkan saat state=qr (dari WS event)
  - Tombol Logout WhatsApp
- **TagManager**:
  - Form: nama + 7 preset color → `POST /api/tags`
  - List existing tags dengan tombol delete

## Environment Variables

| Variable | Default | Deskripsi |
| -------- | ------- | --------- |
| `BACKEND_URL` | `http://localhost:8080` | Server-side rewrite target untuk `/api/*` |
| `NEXT_PUBLIC_WS_URL` | `ws://localhost:8080` | Origin WebSocket (dipakai di browser) |

## Build verification

```bash
npm run typecheck   # tsc --noEmit, harus 0 error
npm run build       # Next.js production build
```

## Troubleshooting

**WS tidak connect:**
- Cek `NEXT_PUBLIC_WS_URL` di `.env.local` mengarah ke port backend (default 8080)
- Cek backend running & route `/api/ws?token=` accessible

**CORS error di browser:**
- Frontend memakai Next rewrite (`/api/*` → `BACKEND_URL`), jadi tidak ada CORS preflight di dev
- Jika deploy frontend dan backend di domain berbeda, tambahkan origin frontend ke `CORS_ORIGINS` env backend

**Login berhasil tapi `/chat` blank:**
- Buka DevTools → Network: cek `/api/contacts` ada error 401? Token mungkin expired (default 24h)
- Logout & login ulang
