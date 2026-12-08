# UI audit 001 - tindak lanjut

Tanggal: 2026-12-08  
Persetujuan: pengguna menyetujui temuan audit 1-6 dan layar UI Fase 2.  
Ruang lingkup perubahan: shell desktop, dashboard, Data Siswa, Manajemen Ujian, dan Kunci Jawaban.

## Perbaikan dan bukti

1. **Kontras:** label kecil memakai warna yang memenuhi 4.5:1 pada latar konten. Batas kontrol dinaikkan ke `#71817b`; pengukuran terendah dari pasangan yang diperiksa adalah 3.17:1 pada keadaan pressed. Pengukuran dilakukan dengan `contrast-check.py` pada skill Human.
2. **Navigasi mobile dan target:** sidebar berubah menjadi drawer dengan tombol Menu, tombol Tutup, overlay tap, dan Escape. Lebar minimum dokumen turun dari 360 px ke 320 px. Target menu, tombol header, serta aksi tabel berukuran minimum 44 px.
3. **Emblem:** kotak bertanda MGA dihapus; header memakai nama teks produk.
4. **Status data:** daftar siswa dan ujian menampilkan status memuat, kosong, dan error dengan tindakan coba lagi. Dashboard menampilkan loading serta pesan error saat ringkasan gagal dimuat.
5. **Keadaan kontrol:** tombol mendapat hover, pressed, disabled, dan focus-visible; field juga mendapat indikator focus-visible.
6. **Status penyimpanan:** label OFFLINE diganti menjadi LOKAL, sesuai lokasi database pada perangkat.

Layar Fase 2 kini memiliki tambah/ubah/hapus dan pencarian siswa, impor CSV/XLSX melalui dialog sistem, manajemen ujian, serta editor kunci jawaban berversi. Nilai atau hasil ujian tidak ditampilkan sebagai data nyata.

## Hasil verifikasi

- `go test ./...`: lulus pada putaran implementasi Fase 2.
- `npm run build`: lulus; TypeScript dan Vite production build berhasil, termasuk build akhir.
- `wails3 build`: lulus; executable Windows berhasil dibuat ulang setelah perubahan UI terakhir.
- Pengukuran kontras pada pasangan teks dan batas komponen yang diperiksa: lulus.
- Browser headless pada viewport 320 px: `innerWidth`, `clientWidth`, dan `scrollWidth` semuanya 320 px pada Dashboard dan Data Siswa.
- Drawer dapat dibuka; fokus berpindah ke tombol Tutup; Escape menutup drawer dan mengembalikan fokus ke tombol Menu.
- Layar Data Siswa berhasil dibuka dan form nama tersedia.

## Verifikasi yang belum dilakukan

Click-through pada jendela Wails desktop, uji drawer layar sentuh, dialog file native, dan pemeriksaan viewport tablet belum dilakukan. Pada uji Fase 1, WebView2 mengalami crash renderer berulang. Karena itu, Delivery Gate R-35 dan konfirmasi visual akhir masih menunggu aplikasi dapat dibuka pada sesi desktop yang berfungsi.
