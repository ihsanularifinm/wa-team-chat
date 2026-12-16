# Panduan Kontribusi

Repo ini memakai **GitHub Flow**: semua perubahan lewat branch kerja dan Pull Request ke `main`. Push langsung ke `main` tidak dipakai, termasuk oleh pemilik repo.

## Persiapan sekali

```bash
git config core.hooksPath .githooks
```

Hook lokal menolak commit langsung di `main`/`staging`, menolak file `.env` yang ikut di-stage, dan memeriksa format pesan commit.

Kebutuhan: Go sesuai `backend/go.mod`, Node 22, pnpm, Docker (Postgres dev). Cara menjalankan ada di [README](./README.md).

## Alur kerja

1. Ambil `main` terbaru, buat branch: `feat/<nama>`, `fix/<nama>`, `chore/<nama>`, atau `docs/<nama>`.
2. Commit kecil dengan [Conventional Commits](https://www.conventionalcommits.org/), contoh `fix(waha): tangani chatId grup`. Isi pesan: apa yang berubah, alasannya, dan hasil uji.
3. Sebelum push, jalankan:
   - backend: `go build ./... && go vet ./... && go test ./...` (dari folder `backend`), lalu `gofmt -l` untuk file yang diubah;
   - frontend: `pnpm typecheck && pnpm build` (dari folder `frontend`).
4. Buka Pull Request ke `main` dengan template yang tersedia. CI harus hijau sebelum merge.
5. Merge memakai squash merge. Branch dihapus setelah merge.

## Aturan

- Perubahan skema database hanya lewat file migrasi baru di `backend/migrations/`. Migrasi yang sudah jalan di server tidak diubah, hanya disusul migrasi baru.
- Variabel env baru wajib ditambahkan ke `backend/.env.example` dengan nilai contoh, tanpa rahasia asli.
- Jangan menulis nama klien, nama orang, atau nomor WhatsApp asli di kode, data uji, dan dokumentasi. Pakai nomor contoh seperti `6280000000001`.
- Uji kirim WhatsApp hanya ke nomor uji milik sendiri, sesekali dan berjeda, supaya nomor tidak diblokir.
- Keputusan arsitektur dicatat di `docs/adr/`.
