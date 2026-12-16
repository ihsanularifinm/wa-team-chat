# ADR 0001: API kompatibel WAHA di listener terpisah

Status: diterima (kontrak sementara, dikunci setelah ada log permintaan nyata dari aplikasi klien)

## Konteks

Aplikasi lain (misalnya aplikasi sekolah) sudah punya integrasi provider "WAHA (server sendiri)": mereka meminta alamat server, API key (`X-Api-Key`), dan nama sesi, lalu memanggil endpoint WAHA seperti `POST /api/sendText`, `GET /api/sessions/{sesi}`, dan menerima webhook pesan masuk.

Backend ini sudah memegang satu akun WhatsApp lewat whatsmeow untuk inbox tim. Menjalankan server WAHA terpisah berarti dua klien untuk satu nomor dan pesan dari aplikasi lain tidak terlihat di inbox.

Prefix `/api` sudah dipakai API dashboard (JWT), jadi endpoint WAHA tidak bisa dipasang di router yang sama tanpa bentrok (`/api/sessions`, `/api/contacts/...`).

## Keputusan

1. Lapisan WAHA ada di paket `internal/wahacompat` dan berjalan di **listener HTTP kedua** (`WAHA_COMPAT_PORT`, bawaan 3000, naik satu bila terpakai). Reverse proxy memetakan domain WAHA (mis. `https://wa.contoh.sch.id`) ke port ini. API dashboard tidak berubah.
2. Lapisan ini **nonaktif** bila `WAHA_API_KEY` (alias `WHATSAPP_API_KEY`) kosong. Kunci dibandingkan dengan waktu konstan; bentuk `sha512:{hex}` didukung seperti WAHA. `/ping` dan `/health` tanpa kunci.
3. Satu backend = satu nomor = satu sesi (`WAHA_SESSION_NAME`, bawaan `default`). Nama sesi lain dijawab 404.
4. Kiriman lewat API memakai klien whatsmeow yang sama dan **dicatat di inbox** sebagai pesan keluar tanpa agen (label pengirim "API"), supaya tim melihat apa yang dikirim aplikasi lain.
5. Webhook keluar meniru WAHA: envelope `{id, timestamp, event, session, me, payload, engine, environment}`, event `message`, `message.any`, `message.ack`, `session.status`, header `X-Webhook-Request-Id`, `X-Webhook-Timestamp`, dan HMAC-SHA512 (`X-Webhook-Hmac`, `X-Webhook-Hmac-Algorithm: sha512`). Tujuan webhook dari env `WHATSAPP_HOOK_*` (global) dan dari `config.webhooks` yang dikirim klien lewat `POST/PUT /api/sessions` (disimpan di `WAHA_STATE_FILE`). Pengiriman lewat antrean dan worker, dengan retry, tanpa memblokir handler whatsmeow.
6. Pengaman anti-blokir: kiriman API diantrekan dengan jeda acak (`WAHA_SEND_DELAY_MIN_MS`..`MAX_MS`) dan batas per menit (`WAHA_SEND_PER_MINUTE`). Bila slot tidak tersedia sebelum batas waktu permintaan, dijawab 429.
7. Engine dilaporkan sebagai `GOWS` (engine WAHA yang juga berbasis whatsmeow), versi `0.1.0-wa-team-chat`.

## Yang belum didukung

- Login dengan kode (`POST /api/{sesi}/auth/request-code`) dijawab 501.
- URL media di webhook pesan masuk selalu `null` (file inbox butuh login dashboard).
- Multi-sesi, grup/kanal/label lewat API WAHA, event `presence.update`, `message.reaction`, `call.*`.
- Mode aman "tolak nomor yang belum pernah berinteraksi".

## Risiko dan hal yang harus dicek

- WAHA tidak mendokumentasikan bentuk respons `sendText`/`sendFile`. Respons kita adalah objek pesan yang sama dengan payload webhook ditambah `key {remoteJid, fromMe, id}`. Sesuaikan setelah melihat field yang benar-benar dibaca klien.
- Kontrak dikunci setelah ada log permintaan nyata dari aplikasi klien terhadap WAHA asli (path, metode, body, field respons yang dipakai).
