## Ringkasan Perubahan
<!-- Apa yang berubah dan alasannya. -->

Closes #<!-- nomor issue, bila ada -->

## Jenis Perubahan
- [ ] `feat`: fitur baru
- [ ] `fix`: perbaikan bug
- [ ] `refactor`: struktur kode tanpa mengubah perilaku
- [ ] `docs` / `chore` / `ci`: dokumentasi, konfigurasi, dependensi, CI

## Bukti Verifikasi
<!-- Screenshot before/after untuk UI, atau ringkasan output test untuk backend. -->
- **Perintah uji yang dijalankan:**
- **Hasil:**

## Migrasi Database / Perubahan Env
- [ ] Tidak ada perubahan skema DB atau `.env`
- [ ] Ada migrasi baru / variabel baru di `.env.example` (jelaskan di bawah)

## Risiko Merge & Rollback
- **Door:** `two-way` (mudah di-rollback) / `one-way` (migrasi destruktif, hapus data)
- **Dampak:**

## Checklist
- [ ] Branch kerja (`feat/*`, `fix/*`, `chore/*`) dari `main`
- [ ] `go build`, `go vet`, `go test` (backend) dan `pnpm typecheck`, `pnpm build` (frontend) lolos di lokal
- [ ] Tidak ada kredensial, token, nomor WhatsApp asli, atau file `.env` yang ikut ter-commit
- [ ] Pesan commit mengikuti Conventional Commits
