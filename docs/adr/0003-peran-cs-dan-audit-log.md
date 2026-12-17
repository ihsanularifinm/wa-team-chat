# ADR 0003: Peran tim CS dan audit log

Status: diterima

## Konteks

Inbox dipakai tim CS 24/7 dengan tiga shift. Pembagian tugasnya: agen L1 di garis depan, agen L2 untuk eskalasi, lead mengatur antrean, manager memantau, QA menilai mutu, dan auditor memeriksa. Sebelumnya hanya ada tiga peran (`superadmin`, `admin`, `agent`), dan setiap agen bisa melihat serta membalas semua chat.

## Keputusan

- Peran: `superadmin`, `admin`, `manager`, `lead`, `agent_l2`, `agent_l1`, `qa`, `auditor`. Migrasi `015` mengubah `agent` lama menjadi `agent_l1`. Token lama yang masih membawa `agent` diperlakukan sebagai L1 sampai kedaluwarsa.
- Matriks izin ada di satu tempat, paket `internal/rbac` (`Can`, `CanSeeChat`, `CanReply`, `CanAssign`), dan ditegakkan di server:
  - `ReadOnlyGuard`: QA dan auditor tidak bisa melakukan aksi tulis apa pun (selain GET).
  - `ContactAccess`: L1 hanya bisa membuka chat di antrean dan chat miliknya. Chat lain dijawab 404 supaya keberadaannya tidak bocor.
  - Membalas chat di antrean otomatis menjadikannya milik pengirim balasan. Lead dan admin boleh membalas chat siapa pun. Manager membalas hanya setelah mengambil alih.
  - Ambil, lepas, dan tugaskan ulang mengikuti `rbac.CanAssign`. Ini juga memperbaiki aturan lama yang hanya mengenali peran `admin` (superadmin diperlakukan seperti agen).
  - Daftar kontak untuk L1 disaring di query (`VisibleTo`), bukan hanya di tampilan.
  - Hub WebSocket tidak mengirim event chat ke pengguna yang tidak boleh melihat chat itu.
- Tabel `audit_logs` (pelaku, peran, aksi, objek, IP, waktu; isi pesan tidak disimpan). Yang dicatat:
  - login berhasil dan gagal;
  - setiap aksi tulis yang berhasil, dan setiap aksi yang ditolak (403);
  - setiap kali auditor membuka isi chat.
  Pengiriman pesan, mengetik, dan tanda baca tidak dicatat karena sudah ada di tabel pesan.
- Audit log bisa dibaca manager, auditor, dan admin lewat `GET /api/audit-logs` dan menu **Admin → Audit Log**.

## Belum ditangani

- Penyaringan event WebSocket untuk chat yang dipindah tangan (agen lama tidak mendapat event bahwa chat sudah bukan miliknya; tampilan perlu memuat ulang daftar).
- Akses berkas media dan rute `/api/messages/{id}/*` belum dicek per chat (ID berupa UUID acak).
- Penguncian akun setelah login gagal berulang belum ada; percobaan gagal sudah tercatat di audit log.
- QA melihat semua chat; pembatasan "hanya chat yang selesai" menunggu status percakapan (PR berikutnya).
