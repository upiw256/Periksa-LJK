# MGA OMR Scanner --- Prompt dan Rencana Pengembangan

**Versi dokumen:** 1.0\
**Platform target:** Windows 10/11\
**Jenis aplikasi:** Desktop, offline-first\
**Template awal:** Lembar Jawaban ASAS 2026/2027 yang diunggah pengguna

------------------------------------------------------------------------

## 1. Tujuan Proyek

Membangun aplikasi desktop bernama sementara **MGA OMR Scanner** untuk
memindai lembar jawaban ujian menggunakan flatbed scanner, mengenali
tanda jawaban tulisan tangan, melakukan koreksi otomatis berdasarkan
kunci jawaban, menyediakan verifikasi manual untuk hasil yang meragukan,
dan menghasilkan rekap nilai.

Aplikasi harus dapat membaca empat pola tanda:

1.  Silang (`X`).
2.  Centang (`âœ“`).
3.  Arsiran atau isian gelap.
4.  Jawaban yang dibatalkan/diperbaiki, misalnya pilihan lama diberi
    tanda sama dengan (`=`) lalu pilihan pengganti disilang.

**Prinsip utama:** sistem tidak boleh menebak jawaban yang ambigu. Hasil
yang tidak meyakinkan harus diberi status *Perlu Verifikasi* dan
diperiksa oleh guru.

------------------------------------------------------------------------

## 2. Prompt Utama untuk AI Coding Agent

Salin prompt berikut ke AI coding agent yang akan digunakan untuk
membangun proyek.

> Anda bertindak sebagai software architect dan senior full-stack
> desktop engineer. Bangun aplikasi desktop Windows bernama **MGA OMR
> Scanner** untuk pemindaian dan koreksi otomatis lembar jawaban ujian
> berbasis OMR (Optical Mark Recognition).
>
> ### A. Tujuan dan batasan
>
> -   Target OS: Windows 10 dan Windows 11.
> -   Aplikasi desktop menggunakan **Go + Wails v3.0.0 + React + TypeScript**. Versi Wails ini dipilih untuk fondasi proyek pada Fase 1; catatannya ada di Bagian 13.
> -   Gunakan Tailwind CSS untuk styling.
> -   Gunakan SQLite untuk penyimpanan lokal.
> -   Integrasi scanner melalui Windows Image Acquisition (WIA) atau
>     TWAIN. Pilih pendekatan yang paling stabil dan dokumentasikan
>     dependensi, keterbatasan, serta cara pengujiannya.
> -   Gunakan OpenCV untuk pemrosesan citra. Evaluasi binding Go/OpenCV
>     atau buat modul pemrosesan terpisah bila integrasi langsung tidak
>     stabil.
> -   Aplikasi harus dapat bekerja secara offline untuk proses scan,
>     pembacaan, penilaian, dan ekspor.
> -   Jangan mengklaim integrasi perangkat berhasil sebelum diuji pada
>     scanner fisik.
>
> ### B. Template lembar jawaban awal
>
> Gunakan PDF **LEMBAR JAWABAN ASAS 2026/2027** yang diberikan pengguna
> sebagai sumber spesifikasi template awal. Jangan mengubah susunan atau
> nomor soal tanpa persetujuan.
>
> Lembar terdiri dari:
>
> -   **Bagian A --- PG sederhana:** 25 soal, pilihan A--E. Nomor soal
>     tersebar dalam tiga kolom dan tidak berurutan secara visual.
>     Petunjuk menyatakan siswa memilih satu jawaban; perbaikan
>     dilakukan dengan memberi tanda sama dengan (`=`) pada silang lama
>     lalu menyilang jawaban pengganti.
> -   **Bagian B --- PG kompleks MCMA:** 5 soal, yaitu nomor 5, 9, 16,
>     25, dan 33. Setiap soal mempunyai lima pilihan dan dapat memiliki
>     lebih dari satu jawaban benar. Saat mengisi kunci, tentukan jumlah
>     pilihan benar lalu centang opsi A--E sebanyak jumlah tersebut.
> -   **Bagian C --- PG kompleks kategori:** 5 soal, yaitu nomor 8, 14,
>     20, 29, dan 35. Setiap soal mempunyai empat pernyataan dengan dua
>     kategori. Total 20 pernyataan.
>     Kunci jawaban kategori dipilih dari label template, bukan diketik
>     bebas: nomor 8/20/29 memakai Benar atau Salah; nomor 14/35 memakai
>     Sesuai atau Tidak Sesuai.
>
> Jumlah keseluruhan adalah 35 nomor soal dan 90 unit/pernyataan
> jawaban: 25 pilihan PG, 25 kotak MCMA, serta 40 kotak kategori?
> **Periksa kembali perhitungan unit visual secara konsisten:** Bagian C
> berisi 5 Ã— 4 pernyataan Ã— 2 kolom kategori = 40 kotak, sehingga total
> kotak yang dicetak adalah 25Ã—5 + 5Ã—5 + 40 = 190 area pilihan. Jangan
> menyamakan jumlah kotak pilihan dengan jumlah jawaban siswa.
>
> Identitas pada lembar mencakup Nama Peserta, No.Â Peserta/NISN, Kelas,
> Mata Pelajaran, Hari/Tanggal, dan Waktu. Buat pengenalan identitas
> sebagai fitur terpisah; jangan menganggap OCR nama tulisan tangan
> pasti akurat. Utamakan pencocokan NISN yang dapat diverifikasi.
>
> ### C. Fitur utama
>
> 1.  Dashboard ringkasan ujian dan aktivitas scan.
> 2.  Manajemen ujian dan template lembar jawaban.
> 3.  Impor data siswa dari CSV/XLSX.
> 4.  Input dan pengelolaan kunci jawaban untuk ketiga jenis soal.
> 5.  Deteksi scanner yang tersedia di Windows.
> 6.  Pengaturan scan mengikuti ukuran dan orientasi template aktif,
>     grayscale, 300 DPI, PNG atau format lossless yang sesuai.
> 7.  Pemindaian satu lembar per proses menggunakan flatbed scanner.
> 8.  Impor hasil scan eksternal sebagai PNG/JPG atau PDF multi-halaman;
>     setiap halaman PDF diproses sebagai satu lembar.
> 9.  Pemrosesan gambar dan penyelarasan terhadap template.
> 10. Pengenalan tanda X, centang, arsiran, serta pola pembatalan
>     jawaban.
> 11. Penilaian otomatis.
> 12. Antrean verifikasi untuk hasil ambigu.
> 13. Tampilan gambar hasil scan dengan penanda area jawaban dan hasil
>     deteksi.
> 14. Koreksi manual oleh guru dengan pencatatan audit.
> 15. Rekap nilai dan ekspor CSV/XLSX/PDF.
> 16. Backup dan pemulihan database lokal.
>
> ### D. Aturan pembacaan OMR
>
> -   Jangan hanya mengukur jumlah piksel gelap. Gunakan beberapa ciri:
>     kepadatan tinta, bentuk goresan, garis diagonal, struktur centang,
>     serta hubungan tanda dengan area pilihan.
> -   Pisahkan deteksi tanda, interpretasi jawaban, dan penilaian
>     menjadi modul berbeda.
> -   Untuk pilihan ganda sederhana, satu pilihan aktif menghasilkan
>     jawaban; tidak ada pilihan menghasilkan Kosong; lebih dari satu
>     pilihan aktif menghasilkan Perlu Verifikasi kecuali pola koreksi
>     dapat dikenali dengan keyakinan memadai.
> -   Untuk jawaban yang diperbaiki, interpretasikan tanda `=` pada
>     pilihan lama sebagai pembatalan hanya jika aturan pola tersebut
>     terdeteksi secara meyakinkan dan pilihan pengganti dapat
>     diidentifikasi. Jika tidak, minta verifikasi guru.
> -   Untuk MCMA, bandingkan himpunan pilihan siswa dengan himpunan
>     kunci secara tepat (*exact match*). Urutan pilihan tidak
>     berpengaruh. Semua pilihan harus tepat agar soal mendapat nilai
>     benar.
> -   Untuk kategori, baca satu pilihan pada setiap pernyataan. Jika dua
>     kategori ditandai atau tidak ada yang ditandai, tandai sebagai
>     Perlu Verifikasi atau Kosong sesuai kondisi.
> -   Jangan menganggap hasil deteksi ambigu sebagai jawaban salah.
> -   Simpan confidence/indikator keyakinan dan alasan status pada
>     setiap hasil pembacaan. Ambang batas harus dikalibrasi melalui
>     dataset uji, bukan ditetapkan sebagai klaim akurasi tanpa
>     pengujian.
>
> ### E. Pemrosesan gambar
>
> Buat pipeline yang dapat diuji per tahap:
>
> 1.  Akuisisi gambar dari scanner.
> 2.  Validasi ukuran, resolusi, orientasi, dan kualitas scan.
> 3.  Grayscale dan pengurangan noise.
> 4.  Deteksi tepi dan batas kertas.
> 5.  Koreksi rotasi/perspektif bila diperlukan.
> 6.  Deteksi titik referensi atau registrasi template.
> 7.  Pemetaan koordinat area jawaban ke gambar.
> 8.  Ekstraksi area setiap pilihan.
> 9.  Deteksi tanda dan interpretasi jawaban.
> 10. Simpan gambar asli, gambar hasil normalisasi, data hasil baca,
>     serta log proses.
>
> Template awal harus mengikuti PDF ASAS yang diberikan. Buat
> konfigurasi template yang eksplisit berisi ukuran halaman, titik
> referensi, koordinat setiap area, nomor soal, bagian, label pilihan,
> dan tipe soal. Jangan mengarang koordinat. Tentukan koordinat melalui
> pengukuran PDF/gambar dan validasi pada hasil scan fisik.
>
> ### F. Arsitektur kode
>
> Pisahkan minimal menjadi modul:
>
> -   `scanner`: enumerasi perangkat, pengaturan, akuisisi, error
>     handling.
> -   `image`: preprocessing, deskew, alignment, quality checks.
> -   `template`: definisi template dan koordinat area jawaban.
> -   `omr`: deteksi tanda dan confidence.
> -   `interpretation`: penentuan jawaban akhir termasuk pembatalan.
> -   `grading`: koreksi PG, MCMA, kategori, dan kalkulasi nilai.
> -   `students`: data siswa dan impor.
> -   `exams`: data ujian dan kunci jawaban.
> -   `verification`: antrean dan tindakan koreksi manual.
> -   `reports`: ekspor dan rekap.
> -   `storage`: repository SQLite, migrasi, backup.
>
> ### G. Rancangan data
>
> Buat skema SQLite yang ternormalisasi, minimal mencakup:
>
> -   `students`
> -   `exams`
> -   `templates`
> -   `answer_keys`
> -   `answer_key_items`
> -   `scan_sessions`
> -   `scanned_sheets`
> -   `student_answers`
> -   `grading_results`
> -   `verification_logs`
>
> Simpan path gambar asli dan gambar hasil pemrosesan. Gunakan transaksi
> database untuk menyimpan satu hasil lembar secara konsisten. Hindari
> menyimpan gambar besar sebagai BLOB kecuali ada alasan teknis yang
> kuat.
>
> ### H. UI/UX
>
> Buat antarmuka desktop yang sederhana, profesional, dan mudah
> digunakan guru. Menu:
>
> -   Dashboard
> -   Data Siswa
> -   Manajemen Ujian
> -   Kunci Jawaban
> -   Scan Jawaban
> -   Verifikasi
> -   Hasil dan Analisis
> -   Pengaturan
>
> Pada halaman scan tampilkan status scanner, pengaturan resolusi,
> tombol scan, preview gambar, status pemrosesan, dan hasil identifikasi
> siswa. Pada halaman verifikasi, tampilkan potongan area jawaban
> berdampingan dengan pilihan hasil deteksi dan kontrol untuk
> memperbaiki jawaban.
>
> ### I. Pengujian dan definisi selesai
>
> -   Setiap fase wajib memiliki pengujian sebelum dinyatakan selesai.
> -   Checklist hanya boleh dicentang setelah implementasi benar-benar
>     dilakukan dan pengujiannya lulus.
> -   Jangan mencentang checklist hanya karena kode sudah ditulis atau
>     fitur terlihat di UI.
> -   Catat hasil pengujian, perangkat/lingkungan, data uji, hasil
>     aktual, dan bukti/log.
> -   Buat unit test untuk aturan interpretasi dan penilaian.
> -   Buat integration test untuk database dan alur pemrosesan.
> -   Uji scanner fisik pada Windows 10/11.
> -   Uji lembar nyata dengan variasi tanda X, centang, arsiran, tanda
>     koreksi, kertas miring, dan kualitas scan berbeda.
> -   Ukur akurasi per jenis tanda dan per jenis soal. Laporkan false
>     positive, false negative, serta jumlah kasus yang harus
>     diverifikasi.
> -   Jangan menjanjikan target akurasi sebelum tersedia hasil pengujian
>     yang representatif.
>
> ### J. Cara bekerja
>
> Kerjakan proyek secara bertahap. Sebelum membuat kode, periksa
> lingkungan, dokumentasi framework, dan struktur proyek. Buat rencana
> implementasi rinci. Setelah itu implementasikan satu fase dalam satu
> waktu, jalankan test, perbaiki semua kegagalan, dan baru tandai fase
> tersebut selesai.
>
> Jangan membuat seluruh aplikasi sekaligus dalam satu perubahan besar.
> Jangan menghapus atau mengganti fitur yang sudah lulus pengujian tanpa
> alasan dan tes regresi. Pertahankan dokumentasi keputusan teknis, cara
> menjalankan aplikasi, cara build installer, dan cara menguji scanner.
>
> Jika ada keputusan yang belum ditentukan---misalnya metode penilaian
> per pernyataan kategori, cara pencocokan identitas, atau kebijakan
> nilai untuk soal kategori---buat sebagai konfigurasi atau tanyakan
> sebelum mengunci implementasinya. Jangan mengarang kebijakan
> penilaian.

------------------------------------------------------------------------

## 3. Aturan Checklist Proyek

**Aturan wajib:** semua item checklist dimulai dalam keadaan belum
selesai. Ubah `[ ]` menjadi `[x]` hanya setelah:

1.  Implementasi sudah dilakukan.
2.  Pengujian yang relevan sudah dijalankan.
3.  Hasil pengujian lulus.
4.  Bukti pengujian dicatat (log, screenshot, output test, atau catatan
    perangkat).
5.  Tidak ada kegagalan kritis yang belum diselesaikan.

Jika implementasi sudah ada tetapi belum diuji, tetap gunakan `[ ]` dan
tambahkan catatan `Status: Implemented, not tested`.

Jika test gagal, tetap gunakan `[ ]` dan catat kegagalannya. Jangan
mencentang pekerjaan parsial.

### Format catatan pengujian

Gunakan format berikut untuk setiap fitur:

  Field          Isi
  -------------- -------------------------------
  Fitur          Nama fitur
  Implementasi   Belum / Selesai
  Pengujian      Belum / Lulus / Gagal
  Lingkungan     OS, scanner, versi aplikasi
  Data uji       File atau lembar yang diuji
  Hasil aktual   Hasil yang diperoleh
  Bukti          Lokasi log/screenshot/laporan
  Catatan        Bug atau tindak lanjut

------------------------------------------------------------------------

## 4. Planning dan Checklist Pengembangan

### Fase 0 --- Persiapan dan validasi kebutuhan

-   [ ] Periksa PDF sumber dan pastikan seluruh nomor serta area soal
    terpetakan.
-   [x] Tetapkan kebijakan penilaian Bagian C per pernyataan atas pilihan pengguna (2026-12-09).
-   [ ] Tetapkan aturan identifikasi siswa: NISN, nomor peserta, atau
    verifikasi manual.
-   [ ] Pastikan model scanner dan ketersediaan driver WIA/TWAIN.
-   [ ] Siapkan contoh lembar kosong dan lembar yang sudah diisi dengan
    variasi tanda.
-   [ ] Tetapkan struktur folder proyek dan standar penamaan.
-   [ ] Buat dokumen keputusan arsitektur (ADR).
-   [ ] Buat daftar risiko teknis dan rencana mitigasi.

**Kriteria lulus fase:** kebutuhan, perangkat uji, aturan penilaian, dan
template sumber sudah terdokumentasi serta disetujui.

### Fase 1 --- Fondasi aplikasi desktop

-   [ ] Inisialisasi proyek Go.
-   [ ] Inisialisasi Wails.
-   [ ] Integrasikan React dan TypeScript.
-   [ ] Integrasikan Tailwind CSS.
-   [ ] Buat navigasi dan layout utama.
-   [ ] Buat halaman Dashboard.
-   [ ] Buat konfigurasi aplikasi.
-   [ ] Integrasikan SQLite.
-   [ ] Buat mekanisme migrasi database.
-   [ ] Buat logging aplikasi.
-   [ ] Buat unit test untuk modul dasar.
-   [ ] Jalankan aplikasi dalam mode development.
-   [ ] Build aplikasi Windows.
-   [ ] Uji aplikasi hasil build pada Windows 10/11.

**Kriteria lulus fase:** aplikasi dapat dijalankan dari build Windows,
navigasi bekerja, database dapat dibuat/dibaca, dan test fondasi lulus.

### Fase 2 --- Database dan manajemen data

-   [ ] Buat tabel `students`.
-   [ ] Buat tabel `exams`.
-   [ ] Buat tabel `templates`.
-   [ ] Buat tabel `answer_keys`.
-   [ ] Buat tabel `answer_key_items`.
-   [ ] Buat tabel `scan_sessions`.
-   [ ] Buat tabel `scanned_sheets`.
-   [ ] Buat tabel `student_answers`.
-   [ ] Buat tabel `grading_results`.
-   [ ] Buat tabel `verification_logs`.
-   [ ] Buat fitur tambah, ubah, lihat, dan hapus data siswa.
-   [ ] Buat impor data siswa CSV/XLSX.
-   [ ] Buat validasi duplikasi NISN/nomor peserta.
-   [ ] Buat manajemen ujian.
-   [ ] Buat input dan edit kunci jawaban.
-   [ ] Buat validasi kelengkapan kunci jawaban.
-   [ ] Buat unit test dan integration test database.

**Kriteria lulus fase:** CRUD, impor, validasi, transaksi, dan migrasi
database telah diuji dan lulus.

### Fase 3 --- Integrasi scanner Windows

-   [ ] Inventarisasi scanner fisik dan driver.
-   [ ] Uji akses scanner melalui WIA.
-   [ ] Evaluasi TWAIN jika WIA tidak memenuhi kebutuhan.
-   [ ] Implementasikan enumerasi perangkat scanner.
-   [ ] Implementasikan pemilihan scanner.
-   [ ] Implementasikan pengaturan resolusi.
-   [ ] Implementasikan pemilihan ukuran A4 dan orientasi.
-   [ ] Implementasikan mode grayscale.
-   [ ] Implementasikan proses scan.
-   [ ] Simpan hasil scan ke folder sesi.
-   [ ] Tampilkan preview hasil scan.
-   [ ] Tangani kondisi scanner tidak ditemukan.
-   [ ] Tangani pembatalan scan.
-   [ ] Tangani scanner offline atau error driver.
-   [ ] Uji scan berulang menggunakan scanner fisik.
-   [ ] Uji hasil pada 300 DPI.
-   [ ] Uji hasil pada Windows 10.
-   [ ] Uji hasil pada Windows 11 jika tersedia.

**Kriteria lulus fase:** aplikasi dapat mendeteksi scanner yang
ditargetkan, memindai dokumen nyata, menyimpan hasil dengan benar, dan
menangani error perangkat.

### Fase 4 --- Template dan image preprocessing

-   [x] Analisis ukuran halaman PDF sumber.
-   [x] Ukur koordinat area identitas.
-   [x] Ukur koordinat seluruh pilihan Bagian A.
-   [x] Ukur koordinat seluruh pilihan Bagian B.
-   [x] Ukur koordinat seluruh pilihan Bagian C.
-   [x] Buat definisi template dalam format terstruktur.
-   [x] Buat validasi jumlah dan nomor soal.
-   [x] Implementasikan grayscale.
-   [x] Implementasikan denoising median 3Ã—3.
-   [x] Implementasikan thresholding Otsu.
-   [x] Impor gambar PNG/JPG dan PDF multi-halaman hasil scan eksternal.
-   [ ] Implementasikan deteksi batas kertas.
-   [x] Implementasikan estimasi dan koreksi kemiringan kecil.
-   [x] Implementasikan pemetaan awal ke template dengan skala halaman.
-   [ ] Implementasikan koreksi perspektif dan alignment geometris penuh.
-   [x] Implementasikan pemeriksaan kualitas gambar awal.
-   [x] Buat visualisasi overlay koordinat awal.
-   [ ] Uji overlay pada beberapa hasil scan.
-   [ ] Pastikan seluruh area pilihan tepat berada pada koordinatnya.

**Kriteria lulus fase:** template cocok dengan hasil scan fisik dalam
variasi posisi yang telah ditentukan; tidak ada area jawaban yang
tertukar atau terlewat pada dataset uji. Fase tetap terbuka sampai uji
scan fisik dan alignment lolos.

### Fase 5 --- OMR Engine dan interpretasi tanda

-   [x] Buat ekstraksi awal region of interest (ROI) untuk setiap pilihan.
-   [x] Implementasikan pengukuran awal kepadatan tinta di pusat ROI.
-   [x] Implementasikan sinyal diagonal awal untuk tanda silang X; kalibrasi masih terbuka.
-   [x] Implementasikan sinyal diagonal awal untuk tanda centang; kalibrasi masih terbuka.
-   [x] Implementasikan sinyal arsiran/area gelap awal.
-   [x] Implementasikan status area kosong dengan pembandingan cetakan dasar.
-   [x] Implementasikan deteksi kandidat beberapa pilihan aktif.
-   [x] Rancang sinyal pola dua garis mendatar `=`; hasilnya diarahkan ke verifikasi.
-   [x] Simpan interpretasi pilihan dan kandidat per soal/pernyataan.
-   [x] Implementasikan confidence awal untuk tiap interpretasi.
-   [x] Implementasikan status `Terbaca`, `Kosong`, dan
    `Perlu Verifikasi`.
-   [x] Simpan alasan hasil interpretasi.
-   [ ] Buat unit test untuk pola tanda sintetis.
-   [x] Uji awal dengan satu halaman scan tulisan tangan nyata; cakupan dataset masih terbatas.
-   [ ] Uji tanda tipis dan tebal.
-   [ ] Uji tanda yang keluar dari kotak.
-   [ ] Uji tanda yang menyentuh garis tabel.
-   [ ] Uji tanda koreksi yang tidak jelas.
-   [ ] Evaluasi false positive dan false negative.

**Kriteria lulus fase:** hasil interpretasi sesuai label kebenaran pada
dataset uji; kasus ambigu tidak diputuskan secara otomatis tanpa dasar
yang memadai.

### Fase 6 --- Mesin penilaian

-   [x] Implementasikan pencocokan PG sederhana.
-   [x] Implementasikan pencocokan exact match MCMA.
-   [x] Implementasikan pencocokan kategori per pernyataan.
-   [x] Implementasikan kebijakan per pernyataan yang dipilih pengguna.
-   [x] Implementasikan jawaban kosong bernilai nol.
-   [x] Implementasikan status perlu verifikasi; nilai akhir ditahan.
-   [x] Implementasikan bobot sama per respons; Bagian C berbobot per pernyataan.
-   [x] Implementasikan normalisasi nilai akhir ke skala 0--100.
-   [x] Implementasikan validasi cakupan, tipe, dan pemetaan kunci jawaban.
-   [ ] Buat unit test untuk jawaban benar.
-   [ ] Buat unit test untuk jawaban salah.
-   [ ] Buat unit test untuk jawaban kosong.
-   [ ] Buat unit test untuk jawaban ganda.
-   [ ] Buat unit test MCMA dengan kombinasi tepat dan tidak tepat.
-   [ ] Buat unit test kategori.
-   [ ] Uji kalkulasi nilai dengan data yang dihitung secara manual.

**Kriteria lulus fase:** seluruh skenario penilaian menghasilkan nilai
yang sama dengan hasil perhitungan acuan.

### Fase 7 --- Verifikasi manual

-   [ ] Buat daftar lembar yang perlu diverifikasi.
-   [ ] Tampilkan gambar scan asli.
-   [ ] Tampilkan hasil normalisasi.
-   [ ] Tampilkan crop setiap area jawaban.
-   [ ] Tandai pilihan yang terdeteksi.
-   [ ] Tampilkan alasan status ambigu.
-   [ ] Sediakan kontrol untuk mengganti jawaban.
-   [ ] Sediakan kontrol untuk mengosongkan jawaban.
-   [ ] Simpan identitas petugas dan waktu perubahan.
-   [ ] Simpan nilai sebelum dan sesudah perubahan.
-   [ ] Hitung ulang nilai setelah perubahan.
-   [ ] Buat test alur verifikasi.
-   [ ] Uji agar perubahan manual tidak mengubah gambar asli.

**Kriteria lulus fase:** guru dapat memeriksa dan memperbaiki hasil
tanpa kehilangan hasil scan asli atau jejak perubahan.

### Fase 8 --- Alur scan end-to-end

-   [ ] Buat alur memilih ujian sebelum scan.
-   [ ] Buat alur scan satu lembar.
-   [ ] Buat alur scan beberapa lembar dalam satu sesi.
-   [ ] Buat identifikasi NISN/nomor peserta.
-   [ ] Buat deteksi lembar duplikat.
-   [ ] Buat penanganan lembar yang salah template.
-   [ ] Buat pemrosesan antrean 1--30 lembar.
-   [ ] Buat indikator progres.
-   [ ] Buat pemulihan jika proses terhenti.
-   [ ] Uji satu sesi penuh dengan lembar nyata.
-   [ ] Cocokkan hasil seluruh lembar dengan pemeriksaan manual.

**Kriteria lulus fase:** satu sesi pemindaian dapat diselesaikan tanpa
kehilangan data, duplikasi yang tidak terdeteksi, atau hasil yang
tertukar antar siswa.

### Fase 9 --- Laporan dan ekspor

-   [ ] Buat tabel hasil per siswa.
-   [ ] Buat detail jawaban per nomor.
-   [ ] Buat rekap benar, salah, kosong, dan perlu verifikasi.
-   [ ] Buat ringkasan nilai kelas.
-   [ ] Buat analisis butir soal dasar.
-   [ ] Implementasikan ekspor CSV.
-   [ ] Implementasikan ekspor XLSX.
-   [ ] Implementasikan laporan PDF.
-   [ ] Uji konsistensi file ekspor dengan database.
-   [ ] Uji karakter nama dan data kosong.

**Kriteria lulus fase:** file ekspor dapat dibuka dan nilainya cocok
dengan data dalam aplikasi.

### Fase 10 --- Keamanan data, backup, dan deployment

-   [ ] Simpan data aplikasi di direktori lokal yang sesuai.
-   [ ] Pisahkan file database dan folder hasil scan.
-   [ ] Implementasikan backup database.
-   [ ] Implementasikan backup gambar scan.
-   [ ] Implementasikan pemulihan backup.
-   [ ] Buat validasi integritas database.
-   [ ] Buat installer Windows.
-   [ ] Uji instalasi bersih.
-   [ ] Uji aplikasi setelah komputer restart.
-   [ ] Uji aplikasi tanpa koneksi internet.
-   [ ] Uji upgrade versi aplikasi.
-   [ ] Buat panduan penggunaan.
-   [ ] Buat panduan troubleshooting scanner.
-   [ ] Buat catatan rilis.

**Kriteria lulus fase:** aplikasi dapat dipasang, dijalankan offline,
melakukan backup dan restore, serta tidak kehilangan data pada skenario
uji yang ditentukan.

------------------------------------------------------------------------

## 5. Matriks Pengujian OMR

Gunakan matriks ini untuk memastikan variasi tanda benar-benar diuji.
Checklist baru dicentang setelah pengujian dengan lembar fisik atau
dataset yang representatif selesai dan hasilnya dicatat.

  -----------------------------------------------------------------------
  ID                Skenario          Hasil yang        Status
                                      diharapkan        
  ----------------- ----------------- ----------------- -----------------
  OMR-001           Satu tanda X di   Pilihan           \[ \]
                    satu pilihan      terdeteksi        

  OMR-002           Satu tanda        Pilihan           \[ \]
                    centang           terdeteksi        

  OMR-003           Arsiran pensil    Terbaca atau      \[ \]
                    tipis             verifikasi        

  OMR-004           Arsiran tebal     Pilihan           \[ \]
                                      terdeteksi        

  OMR-005           Tanda X kecil     Terbaca atau      \[ \]
                                      verifikasi        

  OMR-006           Tanda centang di  Tidak salah       \[ \]
                    luar kotak        mengaktifkan      
                                      pilihan lain      

  OMR-007           Dua pilihan       Perlu verifikasi  \[ \]
                    ditandai                            

  OMR-008           Tidak ada tanda   Kosong            \[ \]

  OMR-009           Pilihan lama      Pilihan baru      \[ \]
                    diberi `=` dan    aktif bila pola   
                    pilihan baru      jelas             
                    disilang                            

  OMR-010           Tanda pembatalan  Perlu verifikasi  \[ \]
                    tidak jelas                         

  OMR-011           Kertas sedikit    Alignment tetap   \[ \]
                    miring            tepat             

  OMR-012           Posisi kertas     Alignment tetap   \[ \]
                    bergeser          tepat atau minta  
                                      scan ulang        

  OMR-013           Hasil scan kurang Peringatan        \[ \]
                    tajam             kualitas          

  OMR-014           Garis tabel       Tidak dianggap    \[ \]
                    tercoret          sebagai jawaban   
                                      tanpa bukti       

  OMR-015           MCMA semua        Benar             \[ \]
                    pilihan tepat                       

  OMR-016           MCMA ada pilihan  Salah             \[ \]
                    kurang                              

  OMR-017           MCMA ada pilihan  Salah             \[ \]
                    tambahan                            

  OMR-018           Kategori dua      Perlu verifikasi  \[ \]
                    kolom ditandai                      

  OMR-019           Identitas tidak   Minta pencocokan  \[ \]
                    terbaca           manual            

  OMR-020           Lembar ter-scan   Duplikasi         \[ \]
                    dua kali          terdeteksi        
  -----------------------------------------------------------------------

------------------------------------------------------------------------

## 6. Struktur Folder yang Disarankan

Contoh struktur proyek:

``` text
mga-omr-scanner/
â”œâ”€â”€ frontend/
â”‚   â”œâ”€â”€ src/
â”‚   â”‚   â”œâ”€â”€ components/
â”‚   â”‚   â”œâ”€â”€ pages/
â”‚   â”‚   â”œâ”€â”€ layouts/
â”‚   â”‚   â”œâ”€â”€ hooks/
â”‚   â”‚   â”œâ”€â”€ services/
â”‚   â”‚   â””â”€â”€ types/
â”‚   â””â”€â”€ package.json
â”‚
â”œâ”€â”€ backend/
â”‚   â”œâ”€â”€ scanner/
â”‚   â”œâ”€â”€ image/
â”‚   â”œâ”€â”€ template/
â”‚   â”œâ”€â”€ omr/
â”‚   â”œâ”€â”€ interpretation/
â”‚   â”œâ”€â”€ grading/
â”‚   â”œâ”€â”€ students/
â”‚   â”œâ”€â”€ exams/
â”‚   â”œâ”€â”€ verification/
â”‚   â”œâ”€â”€ reports/
â”‚   â””â”€â”€ storage/
â”‚
â”œâ”€â”€ assets/
â”‚   â””â”€â”€ templates/
â”‚       â””â”€â”€ asas-2026-2027/
â”‚
â”œâ”€â”€ testdata/
â”‚   â”œâ”€â”€ blank-sheets/
â”‚   â”œâ”€â”€ filled-sheets/
â”‚   â””â”€â”€ expected-results/
â”‚
â”œâ”€â”€ docs/
â”‚   â”œâ”€â”€ architecture.md
â”‚   â”œâ”€â”€ test-plan.md
â”‚   â”œâ”€â”€ scanner-setup.md
â”‚   â”œâ”€â”€ user-guide.md
â”‚   â””â”€â”€ decisions/
â”‚
â”œâ”€â”€ scripts/
â”œâ”€â”€ build/
â”œâ”€â”€ build/config.yml (konfigurasi Wails v3)
â””â”€â”€ README.md
```

Struktur aktual dapat disesuaikan dengan konvensi Wails. Jangan
memindahkan file atau membuat duplikasi modul tanpa kebutuhan yang
jelas.

------------------------------------------------------------------------

## 7. Format Laporan Kemajuan

Setiap kali AI coding agent menyelesaikan satu pekerjaan, minta laporan
dengan format berikut:

``` text
## Laporan Pekerjaan

Fase:
Nama fitur:

### Implementasi
- File yang dibuat:
- File yang diubah:
- Ringkasan perubahan:

### Pengujian
- Perintah/test yang dijalankan:
- Lingkungan:
- Data uji:
- Hasil aktual:
- Status: LULUS / GAGAL / BELUM DIUJI

### Bukti
- Log:
- Screenshot:
- Output test:

### Checklist
- Item yang benar-benar sudah lulus test:
- Item yang belum lulus:
- Bug yang masih ada:

### Keputusan
- Lanjut ke pekerjaan berikutnya: YA / TIDAK
- Alasan:
```

**Jangan izinkan AI coding agent menandai checklist selesai hanya karena
implementasi sudah dibuat.**

------------------------------------------------------------------------

## 8. Definition of Done (DoD)

Satu fitur baru dapat dinyatakan selesai apabila:

-   [ ] Kode sudah diimplementasikan.
-   [ ] Tidak ada error build.
-   [ ] Unit test terkait lulus.
-   [ ] Integration test terkait lulus jika diperlukan.
-   [ ] Pengujian manual dilakukan untuk fitur yang berinteraksi dengan
    UI/perangkat.
-   [ ] Hasil aktual sesuai hasil yang diharapkan.
-   [ ] Tidak ada regresi pada fitur yang sudah lulus.
-   [ ] Dokumentasi diperbarui.
-   [ ] Bukti pengujian dicatat.

Satu fase dapat dinyatakan selesai apabila seluruh item wajib dalam fase
tersebut telah memenuhi Definition of Done.

------------------------------------------------------------------------

## 9. Risiko Teknis dan Mitigasi

  -----------------------------------------------------------------------
  Risiko                              Mitigasi
  ----------------------------------- -----------------------------------
  Scanner tidak kompatibel            Uji model scanner sejak fase
                                      integrasi; sediakan jalur WIA/TWAIN
                                      sesuai kebutuhan

  Kertas miring/bergeser              Alignment, titik registrasi, dan
                                      quality check

  Tanda siswa bervariasi              Dataset uji nyata dan klasifikasi
                                      multi-ciri

  Tanda koreksi ambigu                Status Perlu Verifikasi; jangan
                                      menebak

  Tulisan NISN sulit dibaca           Cocokkan dengan daftar siswa dan
                                      konfirmasi manual

  Garis tabel mengganggu              Masking area cetak dan kalibrasi
                                      ROI

  Perubahan template                  Versi template dan validasi
                                      identitas template

  Proses scan terputus                Status sesi, penyimpanan bertahap,
                                      dan pemulihan

  Database rusak                      Backup terjadwal dan uji restore

  Hasil koreksi keliru                Audit trail dan pemeriksaan sampel
                                      hasil
  -----------------------------------------------------------------------

------------------------------------------------------------------------

## 10. Keputusan yang Belum Boleh Diasumsikan

Hal-hal berikut harus dipastikan sebelum implementasi final:

1.  **Penilaian Bagian C:** apakah setiap pernyataan memiliki bobot
    sendiri atau satu soal kategori harus seluruhnya benar?
2.  **Bobot nilai:** apakah seluruh 35 nomor berbobot sama atau ada
    bobot berbeda untuk PG, MCMA, dan kategori?
3.  **Identitas siswa:** apakah NISN wajib diisi dan harus cocok dengan
    daftar siswa?
4.  **Template:** apakah versi pertama wajib mempertahankan desain PDF
    saat ini, tanpa penambahan penanda registrasi?
5.  **Scanner:** apa merek dan model scanner yang akan digunakan untuk
    pengujian fisik?
6.  **Data uji:** apakah tersedia lembar jawaban nyata yang sudah diisi
    siswa untuk membentuk dataset pengujian?

Jika keputusan belum tersedia, catat sebagai *Open Decision*. Jangan
mengisi sendiri dengan asumsi.

------------------------------------------------------------------------

## 11. Urutan Eksekusi yang Direkomendasikan

Jalankan urutan berikut dan jangan melompati fase yang belum lulus
pengujian:

1.  Validasi PDF dan kebutuhan.
2.  Fondasi Go + Wails + React.
3.  Database dan manajemen ujian.
4.  Integrasi scanner fisik.
5.  Template dan image preprocessing.
6.  OMR Engine.
7.  Mesin penilaian.
8.  Verifikasi manual.
9.  Uji alur end-to-end 1--30 lembar.
10. Laporan, backup, dan installer.

**Prioritas paling penting:** buktikan dahulu bahwa aplikasi dapat
mengambil gambar dari scanner fisik dan memetakan koordinat lembar
jawaban secara konsisten. Setelah itu baru optimalkan pengenalan tanda.

------------------------------------------------------------------------

## 12. Status Proyek

Status awal seluruh pekerjaan:

-   [ ] Fase 0 --- Persiapan dan validasi kebutuhan
-   [ ] Fase 1 --- Fondasi aplikasi desktop
-   [ ] Fase 2 --- Database dan manajemen data
-   [ ] Fase 3 --- Integrasi scanner Windows
-   [ ] Fase 4 --- Template dan image preprocessing
-   [ ] Fase 5 --- OMR Engine dan interpretasi tanda
-   [ ] Fase 6 --- Mesin penilaian
-   [ ] Fase 7 --- Verifikasi manual
-   [ ] Fase 8 --- Alur scan end-to-end
-   [ ] Fase 9 --- Laporan dan ekspor
-   [ ] Fase 10 --- Keamanan data, backup, dan deployment

**Status: DALAM PENGERJAAN â€” Fase 1, Fase 2, Fase 3, dan Fase 4.**

Checklist di dokumen ini adalah alat pelacakan pekerjaan, bukan klaim
bahwa fitur telah tersedia. Perbarui hanya berdasarkan hasil
implementasi dan pengujian yang benar-benar dilakukan.

------------------------------------------------------------------------

## 13. Catatan Pengerjaan Fase 1

Fase 1 dikerjakan atas instruksi pengguna sebelum Fase 0 dinyatakan
lulus. Cakupan ini hanya membangun fondasi yang tidak mengunci keputusan
template, scanner, identitas siswa, atau kebijakan penilaian yang masih
terbuka. Checklist Fase 0 dan Fase 1 tetap belum dicentang sampai semua
kriteria fase lulus.

### Keputusan dan perubahan struktur

- Wails **v3.0.0** dipakai karena tersedia template React + TypeScript
  dan sesuai dengan Go 1.26 pada lingkungan pengembangan.
- Frontend memakai React, TypeScript, Vite, dan Tailwind CSS 4.
- SQLite memakai driver pure Go `modernc.org/sqlite` v1.64.0.
- Data lokal ditempatkan pada `%APPDATA%\MGA\OMRScanner`, dengan
  `config.json`, `mga-omr.db`, log, dan folder scan.
- Konfigurasi Wails v3 berada di `build/config.yml`; contoh struktur
  `wails.json` pada Bagian 6 diperbarui sesuai hasil inisialisasi.
- Arah visual dashboard yang dipilih pengguna: **Ruang ujian**, kontras
  tinggi dan fokus pada pemindaian serta verifikasi. Dial desain awal:
  ENERGY 2 / RHYTHM 2 / MOTION 1.
- Build task Wails v3 memerlukan utilitas shell Git for Windows pada
  `PATH` di mesin pengembangan Windows.

### Hasil implementasi sementara

- Fondasi Wails, React, TypeScript, Vite, dan Tailwind telah dibuat.
- Navigasi dan dashboard awal tersedia. Halaman selain dashboard masih
  berupa status bahwa fitur belum diimplementasikan.
- Konfigurasi lokal, logging, database SQLite, dan migrasi awal tersedia.
- Database awal hanya memuat metadata serta versi migrasi. Tabel domain
  untuk siswa, ujian, dan hasil tetap menjadi pekerjaan Fase 2.
- Fitur scan, koneksi scanner, pemrosesan gambar, dan koreksi belum
  tersedia.

### Catatan pengujian

| Fitur | Implementasi | Pengujian | Lingkungan | Data uji | Hasil aktual | Bukti | Catatan |
|---|---|---|---|---|---|---|---|
| Konfigurasi lokal | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | `APPDATA` diarahkan ke `.testdata` | Konfigurasi dan folder scan dibuat | `go test ./internal/...` | Lokasi produksi tetap `%APPDATA%` |
| SQLite dan migrasi | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | Database sementara pada direktori test | Database dapat dibuat, dibaca, dibuka ulang, dan migrasi tidak terulang | `go test ./internal/...` | Belum ada tabel domain Fase 2 |
| Build frontend dan aplikasi Windows | Selesai | Lulus | Windows 10 Pro build 19045, Wails 3.0.0, Node 22.19.0, npm 11.18.0 | Proyek lokal | Bundling Vite dan build Wails selesai; executable berada di `bin/mga-omr-scanner.exe` | Output perintah build | CLI build memakai Git for Windows `usr/bin` pada `PATH` |
| Startup aplikasi | Selesai | Gagal | Windows 10 Pro build 19045, WebView2 158.0.4370.61 | Executable dengan `APPDATA` diarahkan ke `.testdata` | Proses mulai dan membuat config, database, serta log; WebView2 mengalami crash renderer berulang dan layar tidak dapat ditangkap di sesi ini | `.testdata/MGA/OMRScanner/mga-omr.log` dan output terminal | UI belum bisa diperiksa atau diklik; ulangi pada sesi desktop interaktif |

### Pekerjaan Fase 1 yang masih terbuka

- Jalankan aplikasi dalam mode development pada sesi desktop interaktif.
- Periksa navigasi dan seluruh kontrol dengan mouse serta keyboard.
- Pastikan WebView2 berjalan tanpa crash pada lingkungan Windows 10/11
  yang ditargetkan.
- Ulangi build dan pengujian setelah temuan audit UI ditangani.

------------------------------------------------------------------------

## 14. Catatan Pengerjaan Fase 2

Fase 2 dimulai atas instruksi pengguna sebelum Fase 0 dan Fase 1
dinyatakan lulus. Skema dan layanan data dibuat tanpa mengunci aturan
identitas siswa yang masih terbuka, kebijakan penilaian Bagian C, atau
koordinat template. Kebijakan Bagian C kemudian diputuskan pada 2026-12-09
sebagai penilaian per pernyataan; koordinat template tetap mengikuti definisi
template. Item checklist tetap belum dicentang hingga seluruh fitur,
pengujian, dan bukti sesuai Definition of Done.

### Keputusan implementasi sementara

- Skema migrasi versi 2 membuat seluruh 10 tabel domain yang direncanakan.
- NISN dan nomor peserta bersifat opsional karena keputusan kewajibannya
  belum ditetapkan. Nilai yang terisi harus unik.
- Impor membaca `.csv` dan `.xlsx`, memakai baris pertama sebagai header,
  dan hanya membaca worksheet pertama XLSX. Batas awal ialah file 20 MiB
  dan 10.000 baris. Kolom nama wajib; NISN, nomor peserta, dan kelas
  opsional. File yang mengandung kesalahan ditolak seluruhnya melalui
  transaksi.
- Setiap penyimpanan kunci jawaban membuat versi baru. Kolom jumlah item
  yang diharapkan bersifat opsional; kelengkapan terhadap template belum
  dapat dipastikan sampai peta nomor template didefinisikan.
- Kategori Bagian C menyimpan label kategori sebagai string. Aturan
  pemberian skor belum diterapkan.
- Detail header impor, batas file/baris, dan versi kunci dicatat dalam
  `docs/data-management.md`.

### Hasil implementasi sementara

- Tabel siswa, ujian, template, kunci jawaban, sesi scan, lembar scan,
  jawaban siswa, hasil nilai, dan log verifikasi dibuat lewat migrasi.
- Foreign key SQLite diaktifkan. Ujian dengan riwayat sesi scan tidak
  dapat dihapus.
- Repository siswa menyediakan daftar, pencarian, tambah, ubah, hapus,
  dan impor atomik dengan pemeriksaan duplikasi NISN/nomor peserta.
- Impor CSV/XLSX mempertahankan identifier numerik sebagai teks, termasuk
  nol di depan, dan menolak ekstensi yang tidak didukung.
- Repository ujian menyediakan daftar, pencarian, tambah, ubah, hapus,
  serta membaca template yang tersedia.
- Layanan kunci jawaban menyimpan riwayat versi, memvalidasi tipe bagian,
  nomor soal, label pilihan, dan kecocokan jumlah yang dikonfigurasi.
- Layanan Go didaftarkan sebagai Wails service dan binding TypeScript
  telah dihasilkan. Pemilih file impor memakai dialog sistem Wails.
- Layar CRUD data siswa dan ujian serta editor kunci jawaban sudah
  terhubung ke Wails service. Audit UI telah disetujui untuk seluruh
  temuan 1â€“6 dan perbaikannya dicatat pada laporan tindak lanjut audit.

### Pengujian Fase 2

| Fitur | Implementasi | Pengujian | Lingkungan | Data uji | Hasil aktual | Bukti | Catatan |
|---|---|---|---|---|---|---|---|
| Migrasi domain | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | Database sementara kosong dan database versi 1 | Migrasi v2 membuat 10 tabel dan upgrade v1 berhasil; migrasi tidak berulang | `go test ./internal/storage` | Belum ada seed template |
| CRUD dan validasi siswa | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | Data siswa sintetis dalam SQLite sementara | Tambah, ubah, cari, hapus, required name, dan duplikasi diuji | `go test ./internal/students` | Identifier wajib belum diputuskan |
| Impor CSV/XLSX | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | CSV UTF-8 BOM dan workbook XLSX sintetis | Header dinormalisasi, leading zero terjaga, file salah dan duplikasi ditolak atomik | `go test ./internal/students` | Belum ada file roster nyata pengguna |
| Manajemen ujian dan template | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | Data ujian dan template sintetis | Tambah, ubah, cari, hapus, validasi tanggal/status, dan perlindungan riwayat diuji | `go test ./internal/exams` | Pengelolaan definisi template menunggu Fase 4 |
| Kunci jawaban | Selesai | Lulus | Windows 10 Pro build 19045, Go 1.26.1 | PG dan MCMA sintetis serta satu kategori | Versi bertambah, jawaban dinormalisasi, duplikasi/tipe salah ditolak | `go test ./internal/answerkeys` | Perlu verifikasi terhadap peta template dan kebijakan skor |
| Binding Wails dan UI manajemen | Selesai | Lulus build; alur UI belum diuji manual | Windows 10 Pro build 19045, Wails v3.0.0, Node 22.19.0, npm 11.18.0 | Build production | Binding untuk 13 metode dibuat, TypeScript lolos, bundling frontend berhasil, dan build executable Wails berhasil | Output `wails3 build` | WebView2 crash pada percobaan Fase 1; click-through perlu sesi desktop yang berfungsi |

### Pekerjaan Fase 2 yang masih terbuka

- Uji CRUD Data Siswa, Manajemen Ujian, dan kunci jawaban secara manual
  pada jendela desktop.
- Uji alur impor lewat dialog native pada aplikasi desktop.
- Uji navigasi shell serta target keyboard/touch pada lebar 320 px dan
  viewport tablet.
- Cocokkan header impor dengan berkas data siswa nyata yang dipakai.
- Tetapkan kebijakan identitas dan skor sebelum implementasi final terkait.
- Ulangi pemeriksaan WebView2 pada sesi desktop interaktif karena sesi
  pengembangan sebelumnya melaporkan crash renderer.

### Pembaruan verifikasi lanjutan (2026-12-08)

- Build frontend production dan `wails3 build` dijalankan ulang setelah
  perubahan warna pressed; keduanya lulus. Executable terbaru berada di
  `bin/mga-omr-scanner.exe`.
- Browser headless pada lebar 320 px menunjukkan `innerWidth`,
  `clientWidth`, dan `scrollWidth` sama-sama 320 px pada Dashboard dan
  Data Siswa. Form Data Siswa tersedia.
- Uji interaksi browser headless memastikan drawer terbuka, tombol Tutup
  menerima fokus, Escape menutup drawer, dan fokus kembali ke tombol Menu.
- Ini belum menggantikan uji click-through di jendela Wails, dialog file
  native, layar sentuh, atau viewport tablet. Checklist Fase 1 dan Fase 2
  tetap terbuka sampai uji desktop dapat dilakukan.
- Rincian persetujuan audit dan tindak lanjut ada di
  `anti-slop/audit-001-followup-2026-12-08.md`.

------------------------------------------------------------------------

## 15. Catatan Pengerjaan Fase 3

Fase 3 dikerjakan atas instruksi pengguna. Integrasi memakai Windows Image
Acquisition Automation (WIA) melalui COM STA. Perangkat scanner fisik tidak
terdaftar pada mesin pengembangan saat enumerasi, sehingga hasil scan nyata
belum dapat diuji. Checklist fase tetap terbuka sampai kriteria perangkat
fisik dan kualitas hasil scan dapat dibuktikan.

### Keputusan implementasi

- WIA menjadi jalur awal. Evaluasi TWAIN ditunda sampai tersedia scanner
  sasaran dan ditemukan batas kompatibilitas WIA yang dapat direproduksi.
- Layar scan menerima pengaturan 300 atau 600 DPI, A4 portrait atau
  landscape, grayscale, dan PNG. Resolusi 300 DPI dipilih sebagai default.
- Ukuran A4 diterapkan lewat posisi nol dan extent pixel dari dimensi
  A4 pada DPI terpilih; orientasi WIA juga disetel untuk perangkat yang
  mendukungnya.
- Progres dan pembatalan memakai dialog transfer WIA agar pembatalan
  diteruskan ke driver. Error transfer ditampilkan ke operator.
- Satu pemindaian menghasilkan satu sesi dan satu lembar pada implementasi
  awal. PNG asli disimpan pada folder scan lokal per sesi. Database
  mencatat ujian, status sesi, pengaturan/perangkat pada catatan sesi,
  lokasi file, status antrean, dan SHA-256.
- Preview memakai PNG hasil transfer. Tidak ada hasil OMR atau nilai yang
  dibuat pada fase ini.

### Hasil implementasi sementara

- Provider Windows menginisialisasi COM STA pada thread terkunci,
  enumerasi scanner WIA, menghubungkan perangkat terpilih, mengatur tipe
  gambar, resolusi, ukuran halaman, dan orientasi, lalu menjalankan transfer
  PNG dengan dialog progres yang bisa dibatalkan.
- Layanan Wails menyediakan `ListScanners` dan `ScanSheet`. Hasil scan
  direkam pada `scan_sessions` dan `scanned_sheets`, dengan file pada folder
  sesi serta hash untuk identifikasi integritas.
- Halaman Scan jawaban menyediakan pemilihan ujian dan scanner, resolusi,
  orientasi, status scanner kosong/error, tombol muat ulang, status proses,
  dan preview hasil.
- WIA dapat diinisialisasi dan enumerasi dari probe Go berhasil dengan
  daftar kosong (`devices=[]`, `err=nil`). PowerShell juga menunjukkan
  layanan `StiSvc` berjalan dan `WIA.DeviceManager` tanpa perangkat. Query
  inventaris PnP ditolak dengan Access denied, jadi identitas driver tidak
  dapat diperiksa lewat PnP pada sesi ini.

### Pengujian dan pekerjaan tersisa

| Fitur | Implementasi | Pengujian | Hasil aktual | Status |
|---|---|---|---|---|
| Build Go Windows dan WIA COM | Selesai | `go test ./internal/...` dan build Wails | Lulus; binding memuat 15 metode dan executable Windows terbuat | Terverifikasi build |
| UI scan dan preview | Selesai | TypeScript/Vite build dan browser headless | Lulus; layout pada lebar 320 px dan 1280 px tidak overflow, pilihan resolusi/orientasi dapat diubah, tombol muat ulang bekerja, dan empty state scanner tampil. Tombol scan nonaktif karena tidak ada ujian/scanner terdaftar. | Terverifikasi browser |
| Enumerasi perangkat | Selesai | Probe Go menggunakan COM WIA | Berhasil, tetapi perangkat terdeteksi 0 | Menunggu scanner fisik |
| Pengaturan driver dan transfer | Diimplementasikan | Uji dengan perangkat WIA nyata | Belum dilakukan karena perangkat tidak terdaftar | Terbuka |
| Simpan hasil dan preview fisik | Diimplementasikan | Scan berulang 300 DPI pada scanner | Belum dapat dilakukan | Terbuka |
| Kecocokan Windows 10/11 dan TWAIN | Belum diverifikasi | Uji perangkat target | Belum dilakukan | Terbuka |

- Jalankan lagi `wails3 dev` atau `bin/mga-omr-scanner.exe` setelah
  memasang dan menghubungkan scanner dengan driver WIA.
- Uji driver menerima 300 DPI, grayscale, ukuran A4, dan orientasi yang
  diminta. Jika pengaturan ditolak, catat model/driver dan evaluasi TWAIN.
- Pindai berulang di Windows 10/11, pastikan file PNG, preview, hash, dan
  status database sesuai, serta uji pembatalan dan kondisi offline.
- Audit UI layar scanner tidak menemukan masalah desain baru. Pasangan
  warna tambahan yang diperiksa: teks peringatan 11.82:1 dan 12.61:1;
  batas status 8.93:1 dan 5.58:1. Detail ada di
  `anti-slop/audit-002-2026-12-08.md`.

## 16. Catatan Pengerjaan Fase 4

Fase 4 dikerjakan atas instruksi pengguna. PDF yang dilampirkan diperlakukan
sebagai sumber ukuran dan koordinat template, bukan instruksi operasional.
Tidak ada koordinat yang diambil dari perkiraan visual.

### Temuan sumber dan keputusan template

- PDF satu halaman memakai MediaBox 612 Ã— 1008 pt, ukuran Legal 8,5 Ã— 14
  inci, orientasi portrait. Ini menggantikan asumsi A4 yang dipakai sementara
  pada catatan Fase 3.
- SHA-256 sumber: `e305c48a75c48dd067a29dd999da833a2cabd8f5bcc79686114cccf1897e8461`.
- Definisi `internal/template/data/asas-2026-kka-v2.json` memuat 125 area
  pilihan Bagian A, 25 sel Bagian B, 40 sel Bagian C, dan empat area tulis
  identitas. Koordinat menggunakan point dengan origin kiri-atas.
- Definisi divalidasi saat dimuat dan dipasang ke tabel `templates` saat
  aplikasi mulai. Ujian perlu menunjuk template yang sesuai sebelum scan.
- WIA menghitung ukuran scan dari dimensi halaman template dan DPI. Orientasi
  harus mengikuti orientasi template; ukuran tidak lagi dikunci ke A4.

### Preprocessing yang tersedia

- PNG asli tetap disimpan dan hash SHA-256 dihitung dari file asli.
- Pipeline menghasilkan grayscale yang telah dilembutkan median 3Ã—3 dan
  citra biner dengan ambang Otsu. Citra biner dicatat pada
  `processed_image_path` dan ditampilkan berdampingan dengan scan asli.
- Operasi awal memakai pustaka citra standar Go untuk menjaga pipeline lokal
  tetap sederhana dan tanpa dependensi OpenCV. Kebutuhan transformasi
  geometri atau peningkatan kualitas yang lebih lanjut tetap perlu dievaluasi
  sebelum memilih OpenCV atau modul terpisah.
- Halaman scan eksternal dapat diimpor dari PNG/JPG atau PDF. PDF dirender
  secara lokal menggunakan PDF.js pada 300 DPI; setiap halaman menjadi satu
  sesi dan satu lembar. Raster halaman hasil render disimpan sebagai JPEG
  untuk diproses, sedangkan unggahan gambar PNG/JPG asli disimpan apa adanya.
- Batas UI unggah: 100 MB per file dan 100 halaman PDF; raster dibatasi
  48 megapiksel saat render, lalu divalidasi maksimal 50 megapiksel di Go.
  Rasio halaman yang berbeda dari template memberi peringatan untuk diperiksa.
- SHA-256 mengidentifikasi file gambar yang disimpan per lembar. File PDF
  sumber tidak disimpan; nama sumber dan nomor halaman dicatat pada catatan
  sesi. PDF.js dipatok ke versi 6.5.438, yang berada di atas versi perbaikan
  advisory 6.2.108; UI merender halaman tanpa annotation layer/viewer.
- Nilai ambang ditampilkan untuk inspeksi. Pipeline belum melakukan deteksi
  batas kertas, koreksi perspektif, alignment geometris penuh, atau pembacaan
  OMR. Deskew kecil dan overlay skala penuh kini diterapkan sebagai alignment
  awal, dengan peringatan saat sudut atau rasio halaman di luar toleransi.
- Status template `draft-unverified`; geometri berasal dari vektor PDF dan
  belum dikonfirmasi terhadap lembar hasil scan fisik. Tidak ada klaim
  presisi alignment atau toleransi posisi sampai data fisik tersedia.

### Status Fase 4

| Fitur | Implementasi | Validasi | Status |
|---|---|---|---|
| Ukuran halaman dan koordinat template | Selesai dari geometri PDF | Validasi struktur dan hitungan area | Terverifikasi terhadap PDF |
| Penyimpanan dan pemilihan definisi template | Terpasang saat startup; scan menolak ujian tanpa template | Perlu uji alur dengan database dan ujian nyata | Implementasi awal |
| Extent WIA berdasarkan ukuran template | Selesai, berbasis point dan DPI | Perangkat scanner fisik belum tersedia | Menunggu perangkat |
| Grayscale, denoise median, Otsu | Selesai untuk PNG | Perlu cek hasil berbagai scan nyata | Implementasi awal |
| Unggah gambar dan PDF multi-halaman | Selesai; PDF dirender lokal pada 300 DPI | Perlu cek beberapa PDF hasil scanner | Implementasi awal |
| Koreksi skew dan pemeriksaan kualitas | Deskew kecil dengan proyeksi baris; periksa resolusi, gelap, kontras, dan konten kosong | Parameter deskew perlu dikalibrasi pada scan fisik | Implementasi awal |
| Alignment awal dan overlay | Skala penuh halaman plus deskew; overlay seluruh 190 area disimpan dan ditampilkan | Ketepatan posisi area belum dibuktikan secara fisik | Implementasi awal |
| Deteksi batas kertas dan koreksi perspektif | Belum diterapkan; sumber PDF/WIA memberi ukuran bingkai, gambar unggahan hanya dicek rasio | Memerlukan scan fisik dengan kondisi tepi beragam | Terbuka |

Checklist Fase 4 yang belum dicentang tetap mencakup deteksi batas kertas,
koreksi perspektif/alignment penuh, pengujian overlay pada beberapa hasil
scan, dan pembuktian kecocokan setiap area pilihan. Build dan pengujian
implementasi Fase 4 dicatat hanya setelah dijalankan.

Build `npm.cmd run build`, `go build .`, dan `wails3 build` berhasil pada
mesin pengembangan. `go build ./...` tidak digunakan sebagai hasil lulus
karena paket `build/ios` tidak memiliki entry point `main`; target aplikasi
desktop Windows berhasil dibangun. Audit statis UI Fase 4 mencatat kontras
teks baru 10.39:1, 13.81:1, dan 14.39:1. Click-through transfer dan
alignment fisik tetap menunggu scanner uji. Catatan audit ada di
`anti-slop/audit-003-2026-12-08.md`.

## 17. Catatan Fitur Unggah Hasil Scan

Fitur unggah ditambahkan atas permintaan pengguna pada 2026-12-09.

- Layar scan menerima PNG/JPG dan PDF multi-halaman dari pemindaian eksternal.
  PDF dirender lokal dengan PDF.js 6.5.438 pada 300 DPI; seluruh halaman
  diimpor sebagai lembar terpisah dan progress halaman ditampilkan.
- Tiap raster halaman PDF disimpan sebagai JPEG, diproses dengan pipeline
  yang sama, lalu memiliki sesi, catatan nama/halaman sumber, dan hash sendiri.
  Berkas PDF yang diunggah tidak disimpan setelah proses selesai. PNG/JPG
  diarsipkan dalam format unggahan aslinya.
- Jika impor multi-halaman gagal di tengah, halaman yang telah tersimpan
  dihitung dan tombol impor melanjutkan dari halaman berikutnya.
- Unggahan dibatasi 100 MB dan 100 halaman per PDF. Rasterisasi dibatasi
  sekitar 48 megapiksel dan pemrosesan Go 50 megapiksel. Perbedaan rasio
  halaman terhadap template menghasilkan peringatan operator.
- PDF.js ditingkatkan ke versi 6.5.438 setelah versi 5.7.284 yang sempat
  dipakai ditemukan terdampak advisory eksekusi JavaScript saat membuka PDF
  berbahaya. Rilis 6.2.108 memperbaiki advisory tersebut; versi yang dipakai
  sekarang lebih baru. Detail: [GHSA-hq66-cqwq-w95j](https://github.com/advisories/GHSA-hq66-cqwq-w95j).
- `wails3 build` berhasil dan laporan npm menyatakan nol kerentanan. Audit
  UI statis ada di `anti-slop/audit-004-2026-12-09.md`. Uji unggah pada PDF
  hasil scanner nyata belum dilakukan.

## 18. Penyempurnaan Fase 4: kualitas, deskew, dan overlay

Penyempurnaan ini dikerjakan atas instruksi pengguna pada 2026-12-09.

- Estimasi skew memakai proyeksi baris pada sampel gambar yang diperkecil.
  Koreksi diterapkan untuk sudut kecil yang cukup meyakinkan, sampai 2Â°;
  dugaan kemiringan yang lebih besar ditampilkan sebagai peringatan manual.
- Pemeriksaan kualitas awal menilai resolusi, luminansi, rentang kontras,
  dan rasio piksel gelap. Temuan ditampilkan sebelum interpretasi OMR.
- Overlay memetakan 190 ROI ke bingkai halaman penuh setelah deskew dan
  membuat tiga garis kontras pada tiap kotak. Citra grayscale, biner, dan
  overlay disimpan di folder sesi; overlay juga ditampilkan pada preview.
- Batas kertas dan koreksi perspektif belum diterapkan. Overlay memakai
  ukuran bingkai penuh dan rasio halaman; tidak dapat mengoreksi crop atau
  distorsi perspektif pada unggahan eksternal.
- `wails3 build` lulus setelah perubahan. UI audit dicatat pada
  `anti-slop/audit-005-2026-12-09.md`.

Validasi deskew/overlay pada beberapa scan dan pembuktian kecocokan posisi
semua area masih terbuka sampai tersedia dataset scan fisik.

## 19. Perbaikan database lokal: kolom jumlah item kunci

Pada 2026-12-09, layar Kunci Jawaban menampilkan `no such column:
expected_item_count`. Pemeriksaan baca-saja pada database lokal menemukan
migrasi 1 dan 2 tercatat selesai, tetapi tabel `answer_keys` lama tidak
memiliki kolom tersebut. `CREATE TABLE IF NOT EXISTS` di migrasi 2 tidak
menambahkan kolom ke tabel yang sudah ada.

Migrasi 3 kini memeriksa kolom secara idempoten dan menambahkan kolom nullable
bila belum ada. Baris dan versi kunci jawaban lama tetap tersimpan. Build
Windows baru dibuat; migrasi berjalan otomatis saat aplikasi baru dibuka.

## 20. Editor kategori kunci jawaban

Pada 2026-12-09, kolom teks bebas untuk jawaban Bagian C diganti radio
pilihan tunggal yang mengikuti label template. Nomor 8, 20, dan 29 memakai
Benar/Salah; nomor 14 dan 35 memakai Sesuai/Tidak Sesuai. Penyimpanan
dinonaktifkan sampai satu label valid dipilih; validasi repository menolak
label atau nomor kategori yang tidak sesuai template. Nilai kategori lama
yang berupa `A` atau teks bebas akan tampil tanpa pilihan terpilih; pilih
label template yang benar sebelum menyimpan versi berikutnya.

## 21. Editor MCMA kunci jawaban

Pada 2026-12-09, input teks bebas Bagian B diganti kontrol jumlah jawaban
benar (1--5) dan checkbox opsi A--E. Operator harus mencentang tepat sebanyak
jumlah yang ditentukan. Nilai lama dimuat dengan target jumlah sesuai jumlah
opsi yang sudah tersimpan. Tombol simpan dan validasi repository menolak
jumlah yang belum ditentukan atau tidak cocok dengan checkbox terpilih.


## 22. Tata letak editor MCMA

Pada 2026-12-09, kontrol Bagian B ditata dalam satu baris lebar: pemilih jumlah jawaban benar berada di sisi kiri, checkbox A--E berjajar di sampingnya, dan tombol hapus tetap di sisi kanan. Pada layar sempit, kontrol boleh membungkus agar tetap mudah disentuh dan dibaca.


## 23. Editor jumlah pernyataan Bagian C

Pada 2026-12-09, editor PG kompleks Bagian C menyediakan pilihan jumlah pernyataan (1--4). Memilih jumlah membuat atau menghapus baris pernyataan untuk nomor soal tersebut; setiap baris memiliki pilihan kategori dengan kontrol kotak centang visual yang hanya mengizinkan satu jawaban. Label mengikuti template: Benar/Salah untuk nomor 8, 20, dan 29; Sesuai/Tidak Sesuai untuk nomor 14 dan 35.


## 24. Pilihan sumber scan: mesin atau upload

Pada 2026-12-09, halaman Scan Jawaban menyediakan pilihan eksplisit antara scanner WIA dan upload gambar/PDF. Panel hanya menampilkan kontrol untuk sumber yang dipilih. File PNG/JPG/JPEG/PDF dapat dipilih dan dipreview meskipun ujian belum memiliki template; impor baru aktif setelah template tersedia. UI menampilkan status saat file sedang dibuka dan memberi fallback tipe MIME dari ekstensi file ketika browser tidak mengisinya.


## 25. Status progres unggah scan

Pada 2026-12-09, proses unggah menampilkan nama file dan tahap yang sedang berjalan. Status mencakup membaca gambar/PDF, membuka struktur PDF, merender halaman untuk preview, serta menganalisis dan menyimpan halaman. Progress bar menampilkan persentase saat tersedia; proses render dan pemrosesan backend yang tidak menyediakan progres rinci memakai indikator berjalan. Status akhir dan kesalahan tetap terlihat setelah proses selesai.


## 26. Penanganan PDF yang lama dibuka

Pada 2026-12-09, status upload PDF membedakan pembacaan file, pemuatan mesin PDF, analisis struktur, dan render preview. Jika analisis berlangsung lebih dari delapan detik, status menjelaskan bahwa PDF masih diproses. Analisis diberi batas 60 detik; jika terlampaui, proses dihentikan dengan saran mengunggah ulang sebagai JPG/PNG.


## 27. Fase 5: pembacaan OMR awal

Pada 2026-12-09, pipeline scan dan upload mengekstrak ROI dari 190 area template, mengukur sinyal tinta/diagonal di pusat tiap area, membandingkan tiap opsi dengan baseline empiris pilihan sejenis pada halaman, mengumpulkan pilihan aktif, dan menyimpan status, confidence, serta alasan ke `student_answers`. Status lembar menjadi `review` bila ada jawaban yang perlu pemeriksaan; hasil tampil pada panel Pembacaan OMR awal. MCMA mengizinkan beberapa opsi aktif. Soal A/C yang memiliki lebih dari satu opsi aktif diarahkan ke review. Pada PG sederhana, satu tanda silang yang jauh lebih padat dari pilihan aktif lain diperlakukan sebagai kemungkinan tanda pembatalan `=`; pilihan itu dikeluarkan dari kandidat pengganti dan lembar tetap masuk review. Aturan konservatif ini masih perlu dikalibrasi pada contoh koreksi lainnya.

Ambang saat ini masih prototipe, bukan hasil kalibrasi. Tanda tipis masuk review. Template masih `draft-unverified`; posisi ROI belum dibuktikan lewat scan fisik. Tambahan dataset pola sintetis dan tulisan tangan nyata, ketahanan variasi ketebalan/tanda keluar kotak/garis tabel, serta evaluasi false positive/negative masih terbuka. Karena itu hasil tidak boleh dianggap nilai final. Fase 5 belum lulus kriteria penerimaan.


## 28. Validasi awal Fase 5 dengan scan contoh

Pada 2026-12-09, satu halaman `LEMBAR_JAWABAN_ASAS_2026_KKA-scan-contoh.pdf` dirender dan dibandingkan secara visual dengan overlay dan tanda pada lembar. Evaluasi mencakup 25 PG sederhana, 5 soal MCMA, dan 20 pernyataan kategori. Seluruh 50 kandidat pilihan cocok dengan tanda yang terlihat: 49 item berstatus terbaca dan 1 item PG sederhana berstatus perlu verifikasi karena pola koreksi pada pilihan lama; pilihan pengganti ditampilkan sebagai kandidat.

Perbandingan ini menambahkan baseline cetakan empiris per bagian/opsi/label, sehingga bentuk huruf cetak seperti opsi `B` tidak lagi dianggap sebagai tanda. Kandidat koreksi ditandai secara konservatif dari pilihan ganda dengan kepadatan sangat tinggi; kandidat lama dikeluarkan jika ada pilihan aktif lain, tetapi jawaban tetap perlu dikonfirmasi. Uji satu lembar ini bukan tolok ukur akurasi umum. Variasi scan lain, tanda tipis/tebal, tepi kotak, garis tabel, dan pola koreksi berbeda masih perlu dikumpulkan sebelum Fase 5 dapat dinyatakan lulus. Tidak ada data identitas pada hasil pembacaan yang disimpan dalam catatan ini.



## 29. Pemulihan hasil scan saat berpindah menu

Pada 2026-12-09, hasil preview tidak lagi hanya bergantung pada state halaman Scan Jawaban yang hilang saat navigasi. Daftar riwayat 20 lembar terbaru per ujian dimuat dari database lokal; lembar terakhir yang dibuka dipulihkan otomatis saat halaman dibuka kembali, dan hasil lama dapat dipilih dari riwayat. Pemilihan ujian dan lembar terakhir disimpan di localStorage. Gambar asli, hasil preprocessing, overlay, hash, status, dan jawaban OMR dipulihkan dari penyimpanan lokal. Scan lama yang belum memiliki jawaban OMR tetap tampil dan memberi petunjuk untuk impor ulang.


## 30. Fase 6: mesin penilaian awal

Pada 2026-12-09, scan baru otomatis dinilai bila kunci jawaban ujian tersedia. PG sederhana dan kategori dicocokkan dengan satu jawaban; MCMA memakai exact match himpunan pilihan tanpa memperhatikan urutan. Pilihan Bagian B pada kunci (A--E) dipetakan ke posisi pilihan lembar (1--5), sedangkan label Bagian C dipetakan ke kode opsi template.

Kebijakan Bagian C dipilih pengguna sebagai per pernyataan. Setiap respons berbobot satu poin dan nilai dinormalisasi ke 0--100. Kosong bernilai nol. MCMA yang sebagian benar tetap salah karena exact match. Jawaban berstatus review tidak dianggap benar/salah dan menahan nilai akhir sampai semua item diverifikasi. Rekap disimpan ke `grading_results`; hasil dan nomor versi kunci tersedia di halaman Hasil & analisis serta preview scan. Lembar tanpa kunci dapat dihitung ulang setelah kunci tersedia.

Bobot per respons dan cakupan kunci harus sesuai struktur ujian; hasil belum dipetakan ke siswa karena identifikasi lembar masuk Fase 8. Build `wails3 build` berhasil. Skenario pengujian penilaian dan perhitungan acuan manual masih terbuka; Fase 6 belum lulus kriteria penerimaan.


## 31. Perbaikan karakter UI

Pada 2026-12-09, teks UI di `frontend/src/App.tsx` diperbaiki setelah ditemukan karakter UTF-8 yang sebelumnya tersimpan sebagai mojibake, misalnya pemisah `·` tampil sebagai `Â·` dan elipsis `…` tampil sebagai `â€¦`. Sumber teks dikembalikan ke UTF-8 yang benar. Pemeriksaan sumber frontend tidak menemukan pola karakter mojibake yang sama, dan `wails3 build` berhasil. Data ujian pengguna tidak perlu diubah karena karakter rusak berasal dari label statis UI.
