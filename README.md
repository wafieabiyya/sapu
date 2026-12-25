# sapu

Pembersih disk macOS untuk developer. Memindai dulu, lalu bertanya sebelum menghapus.

*A macOS disk cleaner for developers. It scans first and asks before deleting. The interface is in Indonesian.*

```
$ sapu
Ruang kosong 42.0 GB dari 228.3 GB

Aman dihapus (sapu bersih): 5.1 GB
       2.4 GB  chrome            Cache Chrome               Login dan bookmark tidak ikut
       1.6 GB  uv                Cache uv                   Skrip uv mengunduh ulang library sekali
       1.1 GB  npm               Cache npm                  npm install berikutnya lebih lama

Perlu ditinjau (sapu bersih --pilih ID): 9.5 GB
       8.9 GB  android-emulator  Emulator Android           Data di dalam emulator hilang permanen
       586 MB  playwright        Browser Playwright         Proyek yang memakainya perlu: npx playwright install
```

Angka di atas hanya contoh.

## Pasang

Butuh macOS dan Python 3.9 atau lebih baru. Python bawaan Command Line Tools sudah cukup (`xcode-select --install`). Tidak ada library tambahan.

```bash
mkdir -p ~/.local/bin
curl -fsSL https://raw.githubusercontent.com/wafieabiyya/sapu/main/sapu -o ~/.local/bin/sapu
chmod +x ~/.local/bin/sapu
```

Kalau muncul `command not found`, tambahkan foldernya ke `PATH`:

```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc
```

Untuk melepas, hapus `~/.local/bin/sapu` dan `~/.local/share/sapu`.

## Pakai

| Perintah | Fungsi |
|---|---|
| `sapu` | Pindai saja, tidak menghapus |
| `sapu bersih --simulasi` | Tampilkan apa yang akan dihapus |
| `sapu bersih` | Hapus cache level aman, setelah konfirmasi |
| `sapu bersih --pilih ID,ID` | Hapus item tertentu, termasuk yang perlu ditinjau |
| `sapu bersih --kecuali ID,ID` | Lewati item tertentu |
| `sapu docker` | Rincian Docker; `--bersihkan` untuk image tanpa nama dan build cache |
| `sapu proyek` | Laporkan `node_modules`, virtualenv, dan `vendor` beserta umur proyeknya |
| `sapu cek` | Cari proyek aktif yang dependency-nya hilang |
| `sapu besar` | Folder terbesar di home |
| `sapu riwayat` | Before dan after tiap pembersihan |

Baru pertama kali? Mulai dari `sapu`, lalu `sapu bersih --simulasi`.

## Pengaman

- **Hanya menghapus lokasi yang terdaftar** di `KATALOG` dalam kodenya. Tidak ada input path bebas.
- **Aplikasi yang sedang berjalan dilewati**, misalnya cache Chrome saat Chrome terbuka.
- **Item yang datanya bisa hilang selalu butuh konfirmasi**, walaupun memakai `--ya`.
- **Dependency proyek hanya dilaporkan.** `node_modules` yang tampak lama bisa jadi satu-satunya instalasi proyek yang masih dikerjakan.
- **Volume Docker tidak pernah disentuh**, karena bisa berisi database.
- **Symlink tidak diikuti**, dan `sudo` ditolak.

## Batasan

- Penghapusan bersifat permanen, tidak lewat Trash.
- macOS memblokir beberapa folder, seperti Trash, Foto, dan backup iPhone. `sapu` hanya memberi tahu namanya. Cek ukurannya di System Settings > General > Storage.
- Masih versi awal dan baru dicoba di sedikit Mac. Kalau ada yang aneh, silakan buka issue.

## Menambah item

Tambahkan satu baris `Item` di `KATALOG` pada file `sapu`. Pakai level `aman` hanya kalau isinya dibuat ulang otomatis; selain itu pakai `tinjau`. Lalu jalankan ujinya, yang memakai home tiruan dan tidak menyentuh data asli:

```bash
python3 test_sapu.py
```

## Lisensi

[MIT](LICENSE)
