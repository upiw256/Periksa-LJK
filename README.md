# MGA OMR Scanner

Aplikasi desktop Windows untuk menyiapkan pemindaian dan pemeriksaan lembar jawaban ASAS. Fondasi database dan layar manajemen siswa, ujian, serta kunci jawaban tersedia. Layar scan terhubung ke Windows Image Acquisition (WIA) untuk enumerasi perangkat, pengaturan scan berdasarkan template ujian, transfer, penyimpanan, dan preview grayscale/threshold, koreksi skew kecil, serta overlay koordinat awal. Gambar PNG/JPG serta PDF multi-halaman hasil scan eksternal dapat diimpor; halaman PDF dirender lokal menjadi lembar tersendiri. Definisi awal template Legal ASAS 2026/2027 KKA dimuat saat aplikasi mulai. Validasi alignment fisik dan mesin OMR belum tersedia.

## Toolchain

- Windows 10/11 dengan WebView2 Runtime
- Go 1.26 atau lebih baru
- Wails v3.0.0
- Node.js 22.13 atau lebih baru dan npm
- Git for Windows, termasuk `usr/bin` pada `PATH` untuk task build Wails

Pasang CLI Wails:

```powershell
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
```

## Jalankan dan build

Dari folder proyek:

```powershell
wails3 dev
wails3 build
```

Build Windows menghasilkan `bin/mga-omr-scanner.exe`.

Jalankan pemeriksaan fondasi:

```powershell
go test ./internal/...
Push-Location frontend
npm run build
Pop-Location
```

## Data lokal

Konfigurasi, database SQLite, log, dan hasil scan disimpan di `%APPDATA%\MGA\OMRScanner`. Aplikasi membuat folder tersebut saat pertama kali berjalan. Definisi template PDF sumber disimpan di database; hasil binary threshold ditaruh di folder sesi bersama PNG asli.

Panduan kolom impor siswa dan model kunci jawaban ada di [docs/data-management.md](docs/data-management.md).
