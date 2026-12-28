# Catatan perubahan

Semua perubahan penting Runova. Versi mengikuti [semantic versioning](https://semver.org/); yang terbaru di atas. English: [CHANGELOG.md](CHANGELOG.md).

Perbarui server dengan `sudo runova update` (server 0.2.0 atau lebih lama: jalankan perintah `curl … get.sh | sudo bash` sekali). Perubahan skema database dimigrasikan otomatis setelah cadangan (`runova.db.bak-v<N>-*`); `sudo runova rollback` kembali ke versi sebelumnya beserta database-nya.

## [0.9.0] - 2026-12-28

### Ditambahkan
- Installer mendukung Ubuntu Server 24.04 LTS dengan PostgreSQL 16 dari apt. Ubuntu 26.04 LTS tetap memakai PostgreSQL 18 dari apt.
- Pada server baru, Runova otomatis menyiapkan dan mengaktifkan PostgreSQL Docker jika paket host tidak tersedia. Gunakan `--postgres-docker` untuk langsung memilih Docker saat instalasi.
- Pasang patch PostgreSQL Docker 18 terkelola dengan `sudo runova db update-postgres`. Runova memakai volume dan alamat koneksi yang sama, lalu memulihkan container sebelumnya bila penggantinya gagal melewati pemeriksaan kesiapan.

## [0.8.1] - 2026-12-25

### Diubah
- Halaman memakai seluruh lebar jendela; kartu dashboard dalam satu baris sama tinggi.
- Di mode terang, input, tombol, dan kartu berwarna putih di atas latar yang sedikit lebih gelap; di mode gelap satu tingkat lebih terang dari latar. Kartu aplikasi tidak lagi menyatu dengan latar saat disorot.
- Di halaman aplikasi, judul, baris status, alamat, dan tab sejajar dengan konten di bawahnya.

### Diperbaiki
- Aplikasi yang deploy pertamanya gagal tetap menampilkan ikon bahasanya.

## [0.8.0] - 2026-12-25

### Ditambahkan
- **Dashboard** menjadi menu pertama dan halaman awal setelah login. Admin melihat jumlah pengguna, aplikasi, dan database, status aplikasi, trafik masuk dan keluar, tren beban, RAM, dan disk, serta login gagal 15 menit terakhir. Pengguna lain melihat aplikasi dan kuota miliknya.
- **Key MCP** bisa dibuat, dilihat, dan dicabut dari panel di **Akun → Key MCP**. Membuat key memerlukan password, ditambah kode Authenticator bila 2FA aktif.

### Diubah
- Tampilan baru untuk mode terang dan gelap. Antarmuka memakai Inter; log dan data teknis memakai IBM Plex Mono. Kedua font dilayani dari panel.
- Tampilan ponsel: tabel menjadi kartu yang memuat lagi saat digulir, tab bar bawah memberi ruang untuk setiap label, dan **Lainnya** membuka grid halaman lain.
- **Server → Jaringan** dikelompokkan menjadi alamat panel, akses port aplikasi, dan akses jaringan lanjutan.
- Halaman menampilkan placeholder selagi memuat.

## [0.7.0] - 2026-12-25

### Ditambahkan
- **Server → Database** bisa menyiapkan PostgreSQL 18, MariaDB 11.4, dan MySQL 8.4 di Docker. Setiap engine memakai satu container bersama, volume persisten, dan alamat bridge privat. Admin menentukan engine yang boleh dipakai pengguna untuk membuat database.
- Pengguna dapat membuat dan memilih database dari engine yang diaktifkan. Kuota dihitung lintas engine. Runova membuat kredensial per database Docker dan mengisi environment saat deploy. DBX dan backup bawaan panel tetap tersedia untuk PostgreSQL host.

### Diubah
- Deploy dimulai dari pemilih file yang ringkas atau Docker image, lalu berlanjut ke konfigurasi dan ringkasan.
- Halaman Proyek dan Canvas dihapus. Aplikasi, database, dan catatan proyek lama tetap tersimpan. Tautan proyek lama mengarah ke Aplikasi atau Deploy.

## [0.6.0] - 2026-12-25

### Ditambahkan
- **Server → Migrasi** menampilkan database PostgreSQL yang terdaftar di Runova, dengan pencarian nama atau pemilik dan pagination. Admin bisa memilih satu baris atau mengantrekan hingga 25 database untuk disalin ke Docker. Salinan dibuat berurutan, sementara koneksi produksi tetap memakai database sumber.
- **Server → Database** memberi admin kontrol pembuatan database PostgreSQL baru pada host. Database yang sudah ada tetap bisa diakses. PostgreSQL Docker tersedia sebagai tujuan penyalinan.

### Diubah
- Setelan Server dibagi menjadi tab Ringkasan, Katalog runtime, Database, Migrasi, Jaringan, Kuota, dan Integrasi. Katalog runtime menampilkan logo Java, versi, dan image.
- Proyek dikelompokkan di **Aplikasi**. Halaman deploy memiliki pemilih proyek, pilihan sumber, dan penanda langkah.

## [0.5.0] - 2026-12-25

### Ditambahkan
- Setiap proyek bernama memiliki Canvas sendiri yang menampilkan koneksi aplikasi ke database. Buka dari Proyek atau detail aplikasi. Deploy di dalam proyek mengikuti langkah Sumber, Konfigurasi, dan Tinjau.
- Aktifkan 2FA dari menu akun dengan memindai kode QR di aplikasi Authenticator, lalu masukkan kode enam digit saat login. Operator server dapat memulihkan akses dengan `runova admin reset-2fa USERNAME`.
- **Server → Migrasi ke Docker** menyalin database PostgreSQL terpilih ke PostgreSQL 18 dengan container dan volume terpisah. Runova mengambil snapshot, memeriksa salinan, dan menghentikan container tujuan. Aplikasi produksi tetap memakai database sumber. Pengalihan koneksi dilakukan terpisah.

### Diperbaiki
- Hover dan pilihan aktif di sidebar memakai bentuk membulat dan warna latar yang sama.

## [0.4.0] - 2026-12-24

### Ditambahkan
- Canvas workspace menampilkan aplikasi, database PostgreSQL, dan hubungan yang dikonfigurasi. Klik kartu untuk membuka layanan, simpan posisinya di browser, atau buka DBX self-hosted jika diaktifkan.
- Koneksi MCP hanya-baca menampilkan workspace pemilik key melalui `/mcp`. Buat, lihat daftar, dan cabut key bernama dengan `runova mcp`. Migrasi SQLite 0009 menyimpan hash key dan waktu kedaluwarsa.
- Panel memakai tema gading dan arang dengan penanda menu membulat. Modul terminal dimuat saat dibuka, dan daftar aplikasi memakai kembali informasi server di antara penyegaran.
- **Parameter program untuk JAR dan binary.** Bagian **Parameter** di halaman Deploy dan kolom di Lanjutan → Runtime menerima argumen yang ditambahkan di belakang nama program, misalnya `serve --listen :8080` atau `--spring.profiles.active=prod`; kutip mengelompokkan kata, tanpa shell. Opsi JVM (`-Xmx256m -Dnama=nilai`) pindah ke bagian yang sama. API: `start_cmd` di `POST /api/apps` dan `PATCH /api/apps/{id}` kini berlaku untuk semua jenis app; berlaku setelah deploy ulang.
- **Setelan untuk deploy Docker image.** Runtime `image` baru (mati secara bawaan), `image_max_mb` (bawaan 2048, 1–20000), dan allowlist image (`images_allowlist`, maksimal 20 pola). Allowlist hanya bisa diubah di server lewat `runova panel set --images 'ghcr.io/acme/*,ghcr.io/acme/app'` (`""` mengosongkan); `PUT /api/settings` mempertahankan daftar yang tersimpan.
- **Membuat, men-deploy, dan me-rollback app Docker image.** App image berjalan sebagai `repo@digest` dengan isolasi yang sama seperti app lain (user biasa, batas memori, rootfs read-only); tidak ada artefak yang di-mount. Perintah start opsional (satu baris, `sh -c '...'` bila butuh shell) menggantikan entrypoint image, folder kerja image dipertahankan, dan variabel kosong dibiarkan tidak diatur sehingga nilai bawaan image berlaku. App image wajib memakai path folder absolut dan menyimpan folder yang ditandai `VOLUME` oleh image. Setiap deploy, versi baru, deploy ulang, dan rollback memeriksa lagi runtime image dan allowlist, serta menarik image berdasarkan digest dengan login registry app bila server sudah tidak memilikinya. Health check menunggu sampai 120 detik.
- **Image yang tidak dipakai dibersihkan.** Setelah deploy, image sebuah app dihapus dari server bila sudah di luar 3 deployment terakhir app itu, kecuali masih dipakai app lain, deployment aktif sebuah app, atau unggahan yang menunggu. Menghapus atau kedaluwarsanya unggahan image, juga menghapus app (atau penggunanya), menghapus image-nya dengan aturan yang sama. Penghapusan yang gagal (misalnya container masih memakai image) hanya dicatat di log.
- **Diagnosis kegagalan app image dalam bahasa awam.** Pull image yang gagal kini menyebut image tidak bisa diunduh dari registry (bukan teks runtime Docker Hub). App image yang berhenti karena entrypoint-nya berganti user (`su-exec`, `gosu`) diminta mengisi Perintah start beserta CMD image-nya; yang menulis di luar folder tersimpan diberi tahu folder mana yang perlu disimpan. Token registry tidak pernah muncul di dalamnya.
- **API untuk memeriksa image dan login registry.** `POST /api/images/inspect` `{ref, credential_id?}` menarik image berdasarkan digest dan mengembalikan review seperti unggahan (`GET /api/images/inspect/progress` menampilkan progres pull); pengguna memeriksa satu image sekali jalan (409 bila lebih), dan pemeriksaan dihitung dalam batas unggahan tertunda (pemeriksaan baru menggantikan unggahan image sebelumnya milik pengguna). `GET/POST /api/registry-credentials` dan `DELETE /api/registry-credentials/{id}` mengelola login registry pengguna: token disimpan terenkripsi dan tidak pernah dikembalikan, dicatat di log, atau ditulis ke Aktivitas (`registry.add`, `registry.delete` hanya memuat host dan username); menghapus login yang dipakai app ditolak beserta nama app-nya. `PUT /api/registry-credentials/{id}` `{username, token}` mengganti login salah satu kredensial milikmu (Aktivitas `registry.update`, hanya host dan username), sehingga token yang kedaluwarsa bisa diperbarui walau app memakainya. `PATCH /api/apps/{id}` menerima `registry_credential_id` (`null` mengosongkan; kredensial milik pengguna lain 404, yang untuk registry selain milik image 400); berlaku pada pull berikutnya, tanpa deploy ulang. `GET /api/server` menambah `images_allowlist`, `image_max_mb`, dan `images_bytes`. Terminal kini terbuka untuk app image dan menampilkan "Image ini tidak punya shell" bila image tidak punya `/bin/sh`.
- **Deploy Docker image dari panel.** Deploy → **Image** (muncul setelah admin menyalakan runtime Image): tulis referensi, pilih login registry untuk image privat, lalu Periksa image menarik image dengan bilah progres dan menampilkan port, user, entrypoint, cmd, dan folder kerja, peringatan bila image disiapkan untuk root, Perintah start opsional, serta folder yang ditandai VOLUME oleh image (tercentang dan terkunci). Tab Lanjutan app image mengubah perintah start dan mengganti atau mengosongkan login registry app; Umum menawarkan tag baru sebagai versi baru. **Akun → Registry** (menu akun) menambah, mengganti token, dan menghapus login; token hanya ada di kolom saat diketik. **Server** menampilkan allowlist hanya-baca beserta perintah `sudo runova panel set --images`, mengubah batas ukuran image, dan menampilkan total ukuran image yang dipakai app. App image memakai logo Docker, dan fake backend (`RUNOVA_FAKE_BACKENDS=1`) mengenal dua image contoh.
- **Dokumen, contoh, dan uji end-to-end dengan registry lokal untuk deploy image.** `docs/examples/Dockerfile.runova` (multi-stage, `USER 10001`, data di `/data`, membaca `PORT`) dan `docs/examples/github-actions-image.yml` (build dan push ke `ghcr.io/${{ github.repository }}` setiap push ke `main`); `test/e2e/stack.sh` kini juga menyalakan dua registry lokal (satu dengan login) dan `test/e2e/image.sh` men-deploy, deploy ulang, membuat versi, dan me-rollback app image terhadap keduanya.
- **Membuka database di DBX.** Admin menyalakannya di **Server → DBX** (mati secara bawaan; image [DBX](https://github.com/t8y2/dbx) 0.6.84 yang versinya dikunci, sekitar 430 MB, diunduh saat itu dengan progres). **Database → Buka di DBX** menyalakan DBX milikmu sendiri di tab baru, sudah tersambung ke semua databasemu dengan akun PostgreSQL-mu. Tiap DBX adalah container terkunci (bukan root, read-only, 256 MB, jaringan internal sendiri tanpa internet, tidak menulis ke disk) yang berhenti setelah 15 menit tanpa kegiatan atau 8 jam; paling banyak 3 yang menyala bersamaan, di luar kuota memori. Riwayat dan SQL yang disimpan di DBX hilang saat DBX berhenti, dan ekspor serta impor berjalan sampai sekitar 60 MB. Di server yang punya domain hosting, DBX mendapat alamat sendiri di bawahnya (`dbx.<domain hosting>`, link sekali pakai dan cookie terpisah); tanpa domain hosting, DBX berada di alamat panel dan halaman Server memperingatkannya. Baru: `POST /api/dbx`, `GET /api/dbx` (admin), setelan `dbx_enabled` dan `dbx_domain`, `dbx_enabled` di `GET /api/info`, Aktivitas `db.dbx`. Nama `dbx` kini dicadangkan di domain hosting (app yang sudah memakainya tetap memakainya), dan domain hosting yang dipakai DBX tidak bisa dimatikan atau dihapus. Plugin, AI, MCP, SSH, tunnel, cloud sync, dan backup terjadwal di DBX ditutup.
- **Notifikasi di Telegram.** Admin memasang satu bot untuk server di **Server → Bot Telegram** (token dari @BotFather, disimpan terenkripsi dan tidak pernah dikembalikan). Tiap pengguna menghubungkan akunnya sendiri lewat menu akun → **Notifikasi Telegram** dengan link sekali pakai yang berlaku 10 menit; setelah itu semua yang masuk ke loncengnya juga dikirim ke chat pribadinya, dengan link ke aplikasi bila panel punya domain. Pesan menunggu sampai 24 jam selama Telegram tidak bisa dihubungi, dan memblokir bot memutuskan akun itu dengan catatan di lonceng. Runova hanya menghubungi Telegram, jadi tidak perlu alamat publik atau webhook; bot tidak menerima perintah. Baru: `GET /api/telegram`, `POST`/`DELETE /api/telegram/link`, `PUT`/`DELETE /api/telegram/bot` (admin), Aktivitas `telegram.bot`, `telegram.link`, `telegram.unlink`. Migrasi database `0008`.

## [0.3.15] - 2026-11-18

### Ditambahkan
- **Admin bisa membuka aplikasi pengguna lain dari Pengguna.** Setiap baris menaut ke halaman pengguna baru (`#/users/<id>`): profil, kuota dan pemakaian (aplikasi, memori, disk, database), aplikasinya dengan status, versi aktif, domain, memori, dan deploy terakhir, serta databasenya dengan ukuran. Aplikasi terbuka di halamannya yang biasa (Umum, Deployment dengan timeline, Log live, Monitoring, File, Domain, Lanjutan) di bawah banner "Milik <pengguna> — kamu melihat sebagai admin". `GET /api/users/{id}`; `GET /api/apps?all=1` kini menyebut pemilik tiap aplikasi, dan **Aplikasi → Semua pengguna** menampilkannya di kartu (juga di ponsel dan saat admin belum punya aplikasi).
- Setiap aksi admin di aplikasi orang lain tercatat di Aktivitas dengan target `pemilik/aplikasi` (`target:budi/billing`): restart, stop, jalankan, perubahan domain, membuka log live (`log.view`, paling sering sekali per 10 menit), dan unduhan file (`file.download`). Pemilik mendapat notifikasi saat admin me-restart, menghentikan, atau menjalankan aplikasinya atau mengubah domainnya.

### Diubah
- **Apa yang boleh dilakukan admin di aplikasi pengguna lain kini ditegakkan server.** Admin melihat semuanya dan menjalankan aplikasi (restart, stop, jalankan, domain). Unggah versi baru, deploy ulang, kembalikan versi, ubah pengaturan atau environment, lihat nilai rahasia, ubah file, terminal, dan hapus aplikasi dijawab 403 "Hanya pemilik aplikasi yang bisa melakukan ini"; sebelumnya API mengizinkan sebagian besar itu untuk admin. Nilai rahasia tidak pernah ditampilkan ke admin. Pengguna lain tetap mendapat 404 di semua endpoint, termasuk WebSocket. Matriks dan alasannya di `docs/superpowers/notes/admin-view.md`.

### Diperbaiki
- Membuka aplikasi yang tidak ada (atau milik orang lain, bagi pengguna biasa) menampilkan "Aplikasi tidak ditemukan" dengan jalan kembali, bukan halaman kosong.

## [0.3.14] - 2026-11-06

### Diperbaiki
- **Tab browser yang dibuka sebelum update tidak lagi menampilkan panel lama terhadap server baru.** Setelah `sudo runova update`, tab yang masih terbuka tetap menjalankan kode panel versi sebelumnya, sehingga bisa menampilkan hal yang sudah dihapus dari server (misalnya "Kuota CPU habis (NaN core)" setelah CPU dipakai bersama). Kini setiap respons menyebut build panel (`X-Runova-Panel`, juga di `<meta>` halaman); bila tab melihat build lain, muncul "Runova di server sudah diperbarui" dengan tombol **Muat ulang**, untuk semua pengguna.

## [0.3.13] - 2026-11-06

### Ditambahkan
- **Aplikasi hidup lagi setelah server reboot.** Saat Runova start, ia menyalakan lagi setiap aplikasi yang semestinya jalan (status running atau starting) yang container-nya dibiarkan berhenti oleh Docker. Kebanyakan server (Spring Boot, Go dengan signal handling) keluar 0 pada SIGTERM shutdown Docker, yang tidak pernah dinyalakan lagi oleh restart policy `on-failure`, jadi sebelumnya mereka tetap mati sampai ada yang menekan Jalankan. Aplikasi melewati penantian yang sama seperti Jalankan (status starting, lalu running saat port terbuka, batas waktu JAR, deteksi OOM dan restart), satu per 5 detik supaya banyak JVM tidak berebut CPU. Aplikasi yang dihentikan pengguna atau ditandai gagal tidak disentuh. Tiap aplikasi yang dinyalakan lagi memunculkan satu notifikasi ("Aplikasi … dinyalakan lagi setelah server dimulai ulang") dan satu entri Aktivitas, sekali setiap Runova start.
- Installer mengaktifkan `docker` dan `containerd` saat boot secara eksplisit (idempoten), tidak lagi mengandalkan paket apt.
- `docs/operations.id.md`: apa yang naik sendiri setelah reboot. `test/system/run.sh` me-reboot seluruh server systemd dan memeriksa panel dan aplikasi menjawab lagi.

### Diubah
- **CPU dipakai bersama.** Setiap aplikasi boleh memakai seluruh core server; tidak ada lagi kuota CPU per pengguna maupun ukuran CPU per aplikasi. Saat CPU sibuk, semua aplikasi mendapat bagian sama (bobot bawaan Docker). Yang dibagikan hanya memori dan disk. Isian CPU hilang dari form kuota pengguna, sidebar "Kuota kamu", tabel Pengguna, wizard deploy, kartu Resource di Lanjutan, dan kartu aplikasi. Migrasi database `0006` menghapus kolom CPU; data lain tidak berubah.
- Aplikasi yang dibuat sebelum pembaruan ini dilepas batas CPU-nya saat Runova start, tanpa deploy ulang atau restart.
- **Halaman Server lebih jelas.** Tiap kartu punya satu makna: **CPU server** (beban rata-rata terhadap jumlah core), **Memori server** (terpakai dari total), **Disk server** (terpakai dari total), dan di bawahnya **Memori aplikasi** dan **Disk aplikasi** (berapa yang dibagikan ke aplikasi; untuk disk juga berapa yang sudah terisi). Disk aplikasi memberi peringatan bila aplikasi masih boleh mengisi lebih dari sisa disk server. "Dibagikan" jadi satu-satunya kata untuk jatah aplikasi, di semua halaman.
- Ukuran terukur di samping angka MB dan GB tertulis "< 1 MB", bukan jumlah byte, dan GB memakai satu desimal.
- Grafik CPU aplikasi dihitung terhadap seluruh core server.
- JAR ditunggu 3 menit sampai port-nya terbuka (dulu bergantung pada ukuran CPU-nya), tetap diperpanjang sampai 6 menit selama log-nya bergerak; restart loop atau OOM tetap langsung gagal.

## [0.3.12] - 2026-11-06

### Diperbaiki
- **Aplikasi JAR yang dimatikan karena memori habis saat start tidak lagi tersembunyi di balik "Menunggu aplikasi siap".** Restart policy Docker menyalakan lagi container yang mati sebelum pemeriksaan berikutnya, jadi deploy menunggu sampai batas waktu habis sementara aplikasi berputar start ulang. Kini penantian health mengenali restart (jumlah restart, waktu start, status "restarting", event `die`/`oom` Docker) dan langsung gagal: langkah "Menunggu aplikasi siap" dan kartu masalah menulis "Memori habis (OOMKilled)" beserta sarannya, atau "Aplikasi berhenti dan dinyalakan ulang (exit code N)". Container baru dihapus dan versi lama tetap melayani, seperti deploy gagal lainnya.
- Restart dan Jalankan menghentikan aplikasi yang terus dinyalakan ulang seperti itu dan menandainya gagal dengan diagnosis yang sama; sebelumnya ia berputar terus di latar.
- Saran memori untuk Java menyebut yang menolong: tambah memori (Spring Boot dengan JPA butuh lebih dari 192 MB untuk start), atau `-XX:TieredStopAtLevel=1` bila memori harus kecil. `java.lang.OutOfMemoryError` di log dilaporkan apa adanya.

### Diubah
- **Log viewer baru** di tab Log dan halaman deployment. Tetap halus dengan puluhan ribu baris (hanya baris yang terlihat yang digambar, baris baru masuk sekali per frame, 20.000 baris terakhir disimpan). Mengikuti ujung log selama kamu di sana; scroll ke atas dan tampilan diam dengan tombol "N baris baru" untuk kembali. Satu kolom waktu yang rata dan bisa disembunyikan (timestamp milik aplikasi pindah ke tooltip, jadi tidak ada baris dengan dua waktu). Badge level dan filter level, pencarian dengan sorotan, Enter/Shift+Enter dan "Hanya cocok", stack trace terlipat, warna ANSI, banner tetap seperti aslinya, pilih baris untuk disalin, unduh, bersihkan, dan ukuran huruf. Penanda **"Container dimulai ulang"** muncul setiap kali container start lagi. Tombol Jeda dihapus: scroll ke atas sudah menjeda.
- WebSocket log mengirim `{"type":"start","started_at":…}` lebih dulu; panel menyambung lagi setelah container restart dan melanjutkan tanpa mengulang baris.

## [0.3.11] - 2026-11-05

### Diubah
- README dibuat singkat untuk orang yang memasang Runova: apa yang didapat, screenshot baru (file manager, tabel dan query database, timeline deploy, aktivitas), cara pasang enam langkah, update, dan rollback.
- Materi teknis dipindah dari README ke dokumen sendiri, dalam bahasa Inggris dan Indonesia: `docs/architecture.md`, `docs/domains.md`, `docs/operations.md`, dan `docs/development.md`. Panduan instalasi menautkan ke dokumen itu.

## [0.3.10] - 2026-11-05

### Ditambahkan
- **Pengelola file di tab File.** Breadcrumb yang bisa diklik dengan folder tersimpan di URL (`#/apps/<id>/files?path=storage/2026`), tombol naik satu folder, pencarian, tampilan daftar dan kisi (gambar kecil), urutan Nama/Ukuran/Diubah dengan folder selalu di atas, jumlah isi tiap folder.
- Pilih banyak item (checkbox, Shift-klik, Ctrl+A) untuk diunduh sebagai satu ZIP atau dihapus bersama; keyboard: panah, Enter membuka, Backspace naik, Delete menghapus (dengan konfirmasi), F2 ganti nama.
- Menu baris (⋯ dan klik kanan): pratinjau, unduh (folder sebagai ZIP), ganti nama, pindahkan ke folder lain, salin path di aplikasi (`./storage/x.png`, `/data/storage/x.png`, `/app/storage/x.png`), hapus. Folder tersimpan menjelaskan kenapa tidak bisa diganti nama, dipindah, atau dihapus.
- Unggah banyak file sekaligus atau tarik ke daftar, dengan progres per file; folder baru.
- Panel pratinjau: gambar PNG/JPEG/GIF/WebP dan file teks sampai 1 MB (nomor baris), dengan ukuran, tipe terdeteksi, waktu, dan path. SVG, PDF, dan file lain hanya diunduh.
- Footer berisi jumlah item, ukuran folder, dan bar disk aplikasi (peringatan 80 %, penuh 100 %). Di ponsel baris ringkas dan aksi lewat sheet.
- API: `POST /api/apps/{id}/files/folder`, `POST …/files/move`, `GET …/files/zip`, `GET …/files/info`, `GET …/files/preview`; unggah banyak file. Aktivitas: `file.rename`, `file.mkdir`.
- **Tabel dan Query di halaman Database.** Setelah memilih database: daftar tabelnya (baris, ukuran, kolom dengan tipe, null, default, dan primary key), isi tabel 100 baris per halaman, Kosongkan (truncate) dan Hapus tabel (drop) dengan konfirmasi nama tabel.
- Editor query dengan nomor baris dan Ctrl+Enter: mode Baca (SELECT, WITH, EXPLAIN, SHOW dalam transaksi read-only, 10 detik) atau mode Tulis (juga INSERT, UPDATE, DELETE, TRUNCATE, CREATE/ALTER/DROP TABLE atau INDEX, 30 detik). Satu perintah per jalankan, hasil maksimal 1.000 baris / 5 MB, jumlah baris terpengaruh untuk DML, galat PostgreSQL beserta barisnya. Riwayat 50 query terakhir per database di browser; hasil bisa diunduh sebagai CSV.
- Restore database dari file `pg_dump -Fc` yang diunggah (sampai batas unggah, dengan konfirmasi nama database) dan **Export** dump terbaru sebagai unduhan.
- API: `GET /api/databases/{id}/tables`, `GET …/tables/{table}/data`, `POST …/tables/{table}/truncate`, `DELETE …/tables/{table}`, `POST …/query`, `POST …/restore-upload`, `GET …/export`. Aktivitas: `db.query`, `db.table_truncate`, `db.table_drop`, `db.restore_upload`, `db.export`.

### Diubah
- `DELETE /api/apps/{id}/files` menerima `{"paths": [...]}`; satu path yang ditolak membatalkan semuanya.
- Pekerjaan panel di database pengguna (tabel, query, restore, export) masuk dengan role pengguna itu lewat `127.0.0.1`, tidak pernah lewat role Runova; restore dari backup tersimpan juga. `pg_hba.d/runova.conf` milik Runova kini selalu mengizinkan `127.0.0.1/32` dengan `scram-sha-256`.
- Kartu di tab Lanjutan memakai satu tata letak: judul dan deskripsi di kiri, tombol simpan di kanan footer kartu.

### Diperbaiki
- Folder tersimpan: tombol "Tambah folder" dan "Simpan folder" tidak lagi berhimpitan. Kartu punya keadaan kosong yang jelas, tiap baris menyebut asalnya (terdeteksi atau manual), "Tambah folder" ada di header (di bawah daftar pada halaman Tinjau), "Simpan folder" di footer, aktif hanya setelah ada perubahan dan ditandai "Belum disimpan".

## [0.3.9] - 2026-11-05

### Ditambahkan
- `CHANGELOG.md` dan `CHANGELOG.id.md` untuk semua rilis.

### Diubah
- Catatan rilis GitHub diambil dari bagian changelog versinya (`scripts/changelog.sh`); tag tanpa bagian itu gagal sebelum apa pun dibangun.

### Diperbaiki
- README tidak lagi menyebut 0.3.4 belum rilis.

## [0.3.8] - 2026-11-05

Skema 4 → 5.

### Ditambahkan
- **Workspace aplikasi.** Setiap aplikasi punya workspace yang tampil di panel sebagai `<app>/` (server: `/var/lib/runova/data/<user>/<app>`; container: `/data`, direktori kerja). Path relatif seperti `./storage` masuk ke sana dan tetap ada setelah deploy ulang dan restart.
- **Folder tersimpan terdeteksi otomatis** dari `.env.example`, `application.properties`, dan `application.yml` (`STORAGE_PATH=./storage`, `app.upload-dir`, `spring.servlet.multipart.location`, `${user.dir}/uploads`, …), tampil di halaman Tinjau dan bisa diatur di Lanjutan → Folder tersimpan. Path absolut seperti `/app/storage` dipasang dari workspace, jadi aplikasi yang menulis ke sana tidak lagi gagal "read-only file system". Path sistem, `/tmp`, dan `..` ditolak; link tidak pernah diikuti.
- **Kuota disk per aplikasi.** Pengguna mendapat kuota Disk (bawaan 1024 MB) yang dibagi ke aplikasinya; tiap aplikasi memilih ukuran saat deploy (preset 256/512/1024 MB). Workspace diukur tiap 5 menit dan saat deploy/unggah: peringatan di 80 %, "Disk penuh" dan deploy baru ditolak di 100 %. Aplikasi yang berjalan tidak dihentikan (batas lunak; batas keras butuh XFS project quota).
- **Tab File**: jelajah, unduh, hapus, dan unggah file di workspace (pemilik dan admin; unduhan selalu sebagai file).
- Pemakaian disk di Umum, kartu aplikasi, Pengguna, dan Server.

### Diubah
- `PATCH /api/users/{id}` menggabungkan `quota` ke kuota tersimpan; field yang tidak dikirim tetap.

### Pembaruan
- Aplikasi lama tetap berjalan dengan disk "belum dibatasi" sampai pemiliknya memilih ukuran di Lanjutan. Aplikasi yang menulis ke path absolut: tambahkan path itu di Lanjutan → Folder tersimpan, lalu deploy ulang.

## [0.3.7] - 2026-11-05

### Diperbaiki
- **Deploy ulang aplikasi Spring Boot gagal di "Menunggu aplikasi siap".** Batas 60 detik lebih pendek dari waktu start Spring Boot di 0,5 core (57 detik sendiri, 69 detik saat deploy ulang tanpa jeda). JAR kini menunggu 90 detik per core (minimal 3 menit, maksimal 15 menit), lebih lama selama JVM masih menulis log start-up.
- Restart dan Jalankan menunggu port aplikasi terbuka: "Memulai…", lalu "Berjalan" atau "Gagal" beserta alasannya.
- Health check yang gagal menyebut lama JVM berjalan, baris log terakhir, dan port Tomcat dari log.

### Diubah
- Label port: "Port aplikasi (di dalam container)", "Akses IP", dan port host internal hanya di detail teknis. Port yang dikosongkan di halaman Deploy menampilkan dan menyimpan port yang akan dipakai.

## [0.3.6] - 2026-11-05

### Diperbaiki
- Menutup sidebar membuat halaman kosong. Konten kini mengisi layar dan sidebar bergeser halus (tanpa animasi bila gerak dikurangi).

## [0.3.5] - 2026-11-05

### Diperbaiki
- Mengetik di kolom variabel environment halaman Deploy kehilangan fokus setiap satu huruf.

## [0.3.4] - 2026-11-05

Skema 2 → 4.

### Ditambahkan
- **Timeline deployment.** Setiap deployment mencatat langkahnya (unggahan diperiksa → image runtime → jaringan/data/port → buat → jalankan → tunggu siap → alihkan lalu lintas → hentikan versi lama) beserta durasi, tampil live.
- Diagnosis gagal dalam bahasa awam beserta saran dan detail teknis (port tidak terbuka tepat waktu, OOMKilled, versi Java, Caddy menolak alamat, crash loop dengan exit code terakhir).
- Log container disimpan per deployment, jadi aplikasi yang gagal atau berhenti tetap punya log; penampil log lebar penuh dengan wrap, cari, filter level, stack trace terlipat, salin, unduh, dan lompat ke error pertama.
- **Variabel database terisi otomatis.** Memilih database mengisi variabel terdeteksi seperti `DB_URL`, `DB_HOST`, `DB_USER`, `DB_PASSWORD`, `JDBC_URL`, `SPRING_DATASOURCE_*` (format URL mengikuti aplikasi), termasuk password, tanpa pernah dikirim ke browser; masing-masing bisa diisi sendiri. Petunjuk SSH tunnel di halaman Database.
- **Aktivitas gaya ELK**: sintaks pencarian (`aksi:` `pelaku:` `target:` `ip:` `hasil:`, frasa, pengecualian), rentang waktu, histogram dengan zoom, facet, baris yang bisa dibuka, paging, live.
- **Daftar Pengguna**: cari, filter peran dengan jumlah, kolom bisa diurutkan, paging, bar pemakaian.

### Diubah
- **Halaman Deploy**: unggah, lalu satu halaman Tinjau dengan nama aplikasi di atas, hasil deteksi runtime/Java/port, alamat, database, variabel wajib di depan, preset ukuran, opsi lanjutan terlipat; setelah itu progres deploy tampil live.
- Deploy yang gagal membiarkan aplikasi yang berjalan tetap "Berjalan" dengan peringatan, bukan "Gagal".
- Link akses IP memakai alamat LAN bila IP publik milik proxy; Cek DNS menawarkan "Pakai IP ini" di belakang NAT.
- `GET /api/users` berhalaman (`{items, total, …}`); `GET /api/usage` dihapus.

### Diperbaiki
- JAR mendapat `SERVER_PORT` selain `PORT`, jadi Spring Boot membuka port yang diperiksa Runova.
- Di belakang nginx, subdomain hosting baru gagal dengan `tls: internal error` / 502. Dengan proxy tepercaya terisi, Caddy menerbitkan semua sertifikat dari CA internalnya; nginx boleh mengalihkan port 80 sendiri. Status domain menyebut penyebabnya.
- Badge status, kartu error, kartu halaman Server.
- Pemindaian env binary tidak lagi melaporkan label TLS (`CLIENT_HANDSHAKE_TRAFFIC_SECRET`) sebagai variabel.

### Pembaruan
- Di belakang nginx: pastikan Proxy di depan Runova berisi IP nginx (`sudo runova panel set --trusted-proxy <IP>`). nginx tidak perlu diubah.

## [0.3.3] - 2026-11-04

### Ditambahkan
- **Proxy tepercaya** (`sudo runova panel set --trusted-proxy <IP>`, kartu Server, installer `--trusted-proxy`): di belakang nginx, batas login dan log aktivitas memakai IP asli pengunjung; `X-Forwarded-For` palsu diabaikan.
- Panduan [nginx di depan Runova](docs/nginx-front-proxy.id.md) dengan contoh konfigurasi yang diuji, sertifikat wildcard lewat certbot dan DNS Cloudflare, serta pemecahan masalah `ERR_TOO_MANY_REDIRECTS`.

## [0.3.2] - 2026-11-04

### Diubah
- Ikon aplikasi gaya macOS (roket di atas squircle gelap) untuk logo panel, favicon, touch icon, dan README.

## [0.3.1] - 2026-11-04

### Diubah
- Keluaran terminal installer, `get.sh`, dan binary `runova` dalam bahasa Inggris, dengan progres per langkah dan berkas log (`/var/log/runova-install.log`).
- README dan panduan instalasi berbahasa Inggris secara bawaan; bahasa Indonesia di `*.id.md`.

### Diperbaiki
- Instalasi interaktif dengan `curl … | sudo bash` berhenti diam di Ubuntu 26.04 (sudo-rs). `get.sh` kini bertanya sendiri di terminal.

## [0.3.0] - 2026-11-04

### Ditambahkan
- Banner khusus admin bila ada rilis baru (dicek server tiap 6 jam; bisa dimatikan di Server).
- `sudo runova update [--check] [--version X.Y.Z] [--yes]` dan `sudo runova rollback` (binary sebelumnya dan cadangan database).

## [0.2.0] - 2026-11-03

Skema 1 → 2.

### Ditambahkan
- **Domain hosting**: admin mendaftarkan domain wildcard; pengguna memilih `<label>.<domain>` untuk aplikasinya tanpa mengatur DNS. Cek DNS, sertifikat per subdomain, kuota subdomain = kuota aplikasi.

## [0.1.0] - 2026-11-03

Rilis pertama.

### Ditambahkan
- Installer satu perintah untuk Ubuntu Server 26.04 (Docker, Caddy, PostgreSQL 18, systemd, ufw), panel lewat domain (HTTPS) atau IP:port.
- Unggah `.jar` (Java 8–25), binary Linux statis atau glibc, atau `.tar.gz` dengan `.env.example`; deteksi runtime, port, dan environment; logo bahasa.
- Satu container Docker per aplikasi yang dikeraskan (root read-only, tanpa capability, jaringan sendiri per pengguna), deploy tanpa jeda atau stop-start, rollback, deteksi crash loop, log, terminal web, monitoring.
- Domain dengan HTTPS otomatis lewat Caddy, akses IP per aplikasi.
- Role PostgreSQL per pengguna, database dengan backup harian, restore, dan unduh.
- Pengguna dengan kuota (aplikasi, memori, CPU, database), batas login, log aktivitas, notifikasi.
- Migrasi database berversi dengan cadangan otomatis.

[0.7.0]: https://github.com/aribrilliantsyah/runova/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/aribrilliantsyah/runova/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/aribrilliantsyah/runova/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/aribrilliantsyah/runova/compare/v0.3.15...v0.4.0
[0.3.15]: https://github.com/aribrilliantsyah/runova/compare/v0.3.14...v0.3.15
[0.3.14]: https://github.com/aribrilliantsyah/runova/compare/v0.3.13...v0.3.14
[0.3.13]: https://github.com/aribrilliantsyah/runova/compare/v0.3.12...v0.3.13
[0.3.12]: https://github.com/aribrilliantsyah/runova/compare/v0.3.11...v0.3.12
[0.3.11]: https://github.com/aribrilliantsyah/runova/compare/v0.3.10...v0.3.11
[0.3.10]: https://github.com/aribrilliantsyah/runova/compare/v0.3.9...v0.3.10
[0.3.9]: https://github.com/aribrilliantsyah/runova/compare/v0.3.8...v0.3.9
[0.3.8]: https://github.com/aribrilliantsyah/runova/compare/v0.3.7...v0.3.8
[0.3.7]: https://github.com/aribrilliantsyah/runova/compare/v0.3.6...v0.3.7
[0.3.6]: https://github.com/aribrilliantsyah/runova/compare/v0.3.5...v0.3.6
[0.3.5]: https://github.com/aribrilliantsyah/runova/compare/v0.3.4...v0.3.5
[0.3.4]: https://github.com/aribrilliantsyah/runova/compare/v0.3.3...v0.3.4
[0.3.3]: https://github.com/aribrilliantsyah/runova/compare/v0.3.2...v0.3.3
[0.3.2]: https://github.com/aribrilliantsyah/runova/compare/v0.3.1...v0.3.2
[0.3.1]: https://github.com/aribrilliantsyah/runova/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/aribrilliantsyah/runova/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/aribrilliantsyah/runova/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/aribrilliantsyah/runova/releases/tag/v0.1.0
