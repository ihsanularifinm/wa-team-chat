# ADR 0002: Rute grup untuk kiriman API kompatibel WAHA

Status: diterima

## Konteks

Aplikasi klien (contoh: aplikasi sekolah) hanya mengirim ke nomor pribadi (`62…@c.us`) dan tidak punya pilihan kirim ke grup WhatsApp. Pemilik gateway ingin:

1. pesan ke nomor tertentu masuk ke grup (mis. grup wali kelas), dan
2. pesan tertentu (mis. surat peringatan, rekap) juga terlihat di grup pemantau, tanpa mengubah aplikasi klien.

## Keputusan

- Aturan hidup di gateway (tabel `route_rules`, migrasi 014). **Aplikasi pengirim tidak tahu** pesannya dialihkan atau disalin. Respons ke klien tetap bentuk WAHA normal (201 + objek pesan dengan `to` = nomor yang diminta).
- Dua jenis aturan:
  - `redirect`: kiriman ke **nomor alias** (`match_phone`) dikirim ke grup `target_jid`, bukan ke nomor itu. Satu nomor alias hanya punya satu aturan alihkan aktif (unique index).
  - `copy`: pesan asli tetap ke nomor tujuan. Salinan dikirim ke grup bila nomor tujuan (`match_phone`) dan/atau isi teks (`match_text`, pola dipisah `|`, tanpa beda huruf besar-kecil) cocok. Aturan salin tanpa syarat ditolak.
- Hanya kiriman ke nomor pribadi yang dicocokkan. Kiriman yang memang ke grup tidak dirute. Saat ini hanya `sendText`; media belum dirute.
- Opsi `mask_personal` mengganti data pribadi sebelum dikirim ke grup: nilai baris berlabel (NIK, NISN, alamat, tanggal lahir, nomor HP, email, nama orang tua), email, nomor HP, dan deretan angka 10 digit atau lebih. Ini penyaringan berbasis pola, bukan jaminan. Admin tetap harus memilih grup yang anggotanya berhak melihat isinya.
- Kiriman ke grup memakai pembatas laju sendiri (`WAHA_GROUP_SEND_*`, bawaan 10/menit, jeda 3–6 detik). Salinan dikirim di latar belakang supaya respons ke klien tidak menunggu antrean grup.
- Aturan dikelola di **Admin → Rute Grup** (RBAC admin/superadmin, `/api/route-rules`). Setiap perubahan aturan dicatat di `route_rule_changes` (pelaku, aksi, snapshot). Hapus memakai soft delete (`deleted_at`). Setiap pesan yang dialihkan atau disalin dicatat di `route_logs` (aturan, tujuan asli, tujuan akhir, status, apakah disamarkan).
- Aturan di-cache di memori dan dibaca ulang paling lama tiap 30 detik, atau langsung setelah admin mengubahnya.

## Risiko

- Penerima di grup melihat isi pesan yang awalnya ditujukan ke satu orang tua. Gunakan `mask_personal` dan pilih grup dengan hati-hati.
- Kirim ke grup besar berulang kali menaikkan risiko pembatasan dari WhatsApp. Uji hanya ke grup kecil milik sendiri sampai pemilik nomor mengizinkan.
