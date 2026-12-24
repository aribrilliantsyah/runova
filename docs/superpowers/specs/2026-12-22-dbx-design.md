# Buka database di DBX — desain

Tanggal: 2026-12-22. Status: arah disetujui Kang Ari (DBX web di-host sendiri, dibuka dari panel lewat `/dbx/<kode>`, akses dibatasi per pengguna). Diperbarui 2026-12-23 dengan jawaban atas kelima pertanyaan awal, dan disesuaikan dengan kode tahap 2–4. Bagian bertanda *(usulan)* adalah pilihan penulis yang belum dikonfirmasi.

## Tujuan

Pengguna menekan **Buka di DBX** di halaman Database dan langsung bekerja di [DBX](https://github.com/t8y2/dbx) (klien database web, Apache-2.0) dengan databasenya sudah tersambung, tanpa memasang apa pun dan tanpa login kedua.

**Bukan sasaran (fase 1):** menghapus halaman Tabel dan Query yang lama; mengganti pembuatan database, kuota, password, dan backup; menyimpan riwayat query atau SQL tersimpan di DBX; membuka database selain PostgreSQL Runova.

**Anti-sasaran** (gagal walau fiturnya jalan)
- Pengguna bisa memakai DBX, koneksi, atau isi database pengguna lain.
- Link `/dbx/<kode>` berguna bagi orang yang tidak login sebagai pemiliknya.
- Cookie sesi Runova sampai ke container DBX.
- Container DBX melemahkan `checkSpec`, punya akses internet, atau bisa menjangkau container app.

## Hasil uji coba

Diuji di GitHub Actions dengan `t8y2/dbx:0.6.84`, batas memori 128, 256, dan 512 MB, memakai data palsu dan proxy tiruan.

| Hal | Hasil |
|---|---|
| User `100001`, rootfs read-only, tanpa capability, no-new-privileges | Jalan, siap dalam 0,3–0,4 detik |
| Memori | 10 MB diam, 30 MB tersambung, puncak 47–65 MB dengan satu tab browser |
| `DBX_PUBLIC_BASE_PATH=/dbx/<kode>` di dalam iframe | Jalan, tanpa permintaan gagal dan tanpa permintaan ke host lain |
| Koneksi diisi lewat `POST /api/connection/save` | Langsung muncul, tanpa layar password |
| Role pengguna ke database pengguna lain | Ditolak PostgreSQL |
| Container di jaringan lain | Tidak terjangkau |
| Ukuran image | ±430 MB di disk, dipakai bersama |

Yang ditemukan dan harus ditangani: nama database lain terlihat di daftar; `GET /api/connection/list` mengembalikan password koneksi ke browser; menu plugin, driver, dan AI tetap tampil.

**Uji lanjutan (2026-12-23)**, dengan `ufw` aktif, `/app/data` di tmpfs, dan dua nama host di satu situs:

| Hal | Hasil |
|---|---|
| Satu koneksi, dua database milik sendiri, `visible_databases` | Keduanya tampil di layar, database pengguna lain tidak. API DBX dan SQL tetap mengembalikan nama lain |
| PostgreSQL lewat gateway jaringan internal, `ufw` aktif | Terjangkau; internet tidak |
| Tab baru dengan tiket di host terpisah | Jalan; tiket kedua kali 403, tanpa cookie DBX 401 |
| Skrip di halaman DBX menyerang panel, tanpa CSP | Jawaban panel tidak terbaca, semua perubahan data ditolak karena `Origin` berbeda. GET tetap sampai dengan cookie panel dan tanpa `Origin` |
| Hal yang sama dengan CSP | Tidak satu pun permintaan sampai ke panel |
| CSP | Jalan setelah 4 skrip inline di `index.html` DBX diizinkan lewat hash |
| Plugin, AI, SSH, tunnel, dan backup ditutup 403 | DBX tetap jalan dan isi tabel tampil; tombol menunya masih terlihat |
| Ekspor tabel, 256 MB | 60 MB berhasil (puncak 147 MB), 100 MB berhasil tetapi mepet (223 MB), 200 MB membuat container mati kehabisan memori, di tmpfs maupun disk |
| `/app/data` dibatasi 64 MB | Berkas yang terlalu besar ditolak dengan pesan galat, container tetap hidup |
| Impor SQL | 60 MB berhasil (puncak 169 MB) |
| Koneksi PostgreSQL | 1 per database; tiap tab query menambah satu. 30 tab bersamaan menghabiskan batas role (20), dan app milik pengguna itu ikut ditolak PostgreSQL |
| Koneksi menganggur | Tidak dilepas sendiri; dengan `idle_disconnect_secs` 30 semuanya dilepas dalam 75 detik |
| Tab dibiarkan terbuka | Meminta `/api/database-backups` tiap 2 detik dan menahan aliran `/api/events` |

**Belum diuji:** installer lengkap di Ubuntu 26.04, sertifikat sungguhan, dan pemakaian lama oleh beberapa pengguna sekaligus.

## Pendekatan

1. **Satu container DBX per pengguna, menyala saat dibuka (dipilih).** Batas antarpengguna dijaga oleh container, jaringan, dan role PostgreSQL yang terpisah.
2. Satu DBX bersama: paling hemat, tetapi DBX 0.6.84 hanya mengenal satu password. Semua orang yang masuk melihat semua koneksi, jadi ditolak. PR multi-pengguna DBX (#5842) belum di-merge.
3. Tautan `dbx://` ke DBX desktop: tanpa beban server, tetapi pengguna harus memasang aplikasi dan menjangkau port 5432. Bukan yang diminta.

## Keputusan

### 1. Alur

```text
POST /api/dbx                         # user; tanpa id: satu DBX untuk semua databasenya
  DBX menyala di setelan server? pengguna punya database?
  container pengguna sudah jalan? → pakai lagi
  belum → ambil slot → buat jaringan → buat container → tunggu siap
  login ke DBX → samakan koneksi dengan semua database milik pengguna
  ← {"url": "…"}                      # bentuknya di bagian 4
panel membuka url di tab baru (noopener)

/dbx/{kode}/…                          # setiap permintaan
  sesi Runova sah? kode milik pengguna ini? jalur diizinkan? → teruskan
```

- **Tab baru** (diputuskan): layar DBX padat, dan halaman panel tidak menjadi `parent` dari DBX.
- **Satu pengguna, satu DBX, semua databasenya** (diputuskan): tombolnya satu di halaman Database, bukan per baris. Setiap kali ditekan, daftar koneksi disamakan dengan database milik pengguna saat itu, jadi database yang baru dibuat ikut muncul dan yang sudah dihapus hilang.
- Hanya pemilik. Admin tidak bisa membuka DBX pengguna lain, sama seperti Tabel dan Query sekarang.
- Dua klik bersamaan tidak boleh membuat dua container: pembuatan dikunci per pengguna.

### 2. Kode dan sesi

- Kode: 128 bit acak, dibuat baru setiap container dibuat, hanya disimpan di memori. Kode **bukan** pengaman; ia hanya memilih instance.
- Tidak login → 401. Login sebagai pengguna lain atau kode tidak dikenal → 404, supaya tidak membocorkan bahwa kodenya ada.
- Sesi diperiksa pada setiap permintaan. Koneksi panjang (SSE, WebSocket) diperiksa ulang tiap 30 detik dan diputus bila sesinya berakhir.
- Container dihentikan saat pengguna dinonaktifkan atau dihapus, password database diganti, atau password Runova-nya diganti.

### 3. Proxy

Handler `/dbx/{kode}/` di Runova memakai `httputil.ReverseProxy` bawaan Go ke IP container; tidak ada port host. Caddy hanya perlu route baru bila DBX memakai host sendiri (bagian 4).

- **Cookie dari browser dibuang semua**, diganti sesi `dbx_session` yang dipegang Runova. `Set-Cookie` dari DBX tidak diteruskan. `Authorization` ikut dibuang.
- Password DBX acak per container, hanya di memori. Runova tidak login ulang di tengah jalan: DBX hanya kehilangan sesinya bila container-nya mulai ulang, dan saat itu koneksinya ikut hilang. Menekan **Buka di DBX** lagi memulihkan keduanya.
- Aturan `sameOrigin` tetap berlaku untuk permintaan yang mengubah data; permintaan `Upgrade` ditolak, karena satu-satunya WebSocket DBX adalah untuk Redis.
- **Semua jalur memakai daftar izin**, bukan daftar larangan, karena DBX sering menambah fitur. Di luar `/api/` hanya GET dan HEAD untuk berkas statis yang diteruskan; `/mcp` berada di luar `/api/` dan ditutup. Yang dibutuhkan PostgreSQL (koneksi, skema, query, ekspor, impor, riwayat, setelan tampilan) dibuka; selain itu 403. Yang pasti ditutup: login/setup/logout/ganti password, plugin, agent dan driver JDBC, AI, MCP, cloud sync, SSH dan tunnel, backup terjadwal, cek pembaruan. Daftar persisnya disusun dari rute versi yang dikunci dan dijaga tes.
- Batas unggah adalah yang terkecil dari `upload_limit_mb` dan 60 MB, ditolak di proxy: DBX menampung seluruh unggahan di RAM.

### 4. Asal (origin) yang sama dengan panel

Ini risiko terbesar desain ini. `panel.domain/dbx/…` satu origin dengan panel. Bila DBX punya celah XSS, misalnya saat menampilkan isi tabel yang ditulis pengunjung aplikasi, skrip itu bisa memanggil API Runova sebagai pengguna yang sedang login. Bila korbannya admin, dampaknya seluruh server. Membuang cookie di proxy **tidak** mencegah ini, karena browser sendiri yang mengirim cookie ke `/api/`.

| Pilihan | Perlindungan | Biaya |
|---|---|---|
| A. Path yang sama (`panel.domain/dbx/<kode>`) + CSP | Mempersulit, bukan batas pasti | Tidak ada |
| B. Host sendiri di domain hosting (`dbx.<domain hosting>`) | Origin berbeda: browser melarang skrip DBX membaca jawaban API panel, dan panel menolak perubahan data darinya | Satu route dan sertifikat Caddy, dan tiket sekali pakai |

Keberatan atas domain terpisah: setiap server jadi butuh dua domain. B menjawabnya dengan memakai **domain hosting** yang sudah didaftarkan admin untuk alamat app. Record wildcard-nya sudah mencakup `dbx.<domain hosting>`, jadi tidak ada domain atau record DNS baru. DBX tidak memakai subdomain dari domain panel: `dbx.runova.prodak.id` tidak tercakup record mana pun dan harus dibuat manual. Bila subdomain di domain hosting diarahkan satu per satu (misalnya Cloudflare Tunnel tanpa rute wildcard), nama `dbx` perlu ditambahkan sekali.

**B bila server punya domain hosting yang aktif** (disetujui Kang Ari); bila tidak, A *(usulan)* dengan peringatan risikonya di setelan. Alasannya: Runova memegang Docker di seluruh server, jadi satu celah di aplikasi pihak ketiga yang sering berubah sebaiknya tidak cukup untuk mengambil alih panel.

- **B:** `POST /api/dbx` mengembalikan `https://<dbx_domain>/open?t=<tiket>`. Tiket acak, sekali pakai, berlaku 30 detik, terikat ke sesi Runova pengguna. Host DBX menukarnya dengan cookie khusus `__Host-runova_dbx` (HttpOnly, Secure, `SameSite=Strict`) lalu membuka `/dbx/<kode>/` lewat halaman kecil dengan `meta refresh`, bukan redirect: setelah redirect browser masih menganggap panel sebagai asal navigasi dan menahan cookie `Strict` bila kedua domain beda situs. Awalan `__Host-` perlu karena app pengguna berada di domain hosting yang sama dan bisa memasang cookie untuk domain induknya. Cookie itu tidak diterima API panel, dan mati bersama sesi Runova-nya. Host DBX hanya melayani `/open` dan `/dbx/…`, dan domain panel tidak melayani `/dbx/…`; pemisahannya berdasarkan `Host` di Runova.
- **Nama `dbx`** ditambahkan ke label cadangan domain hosting. Bila sudah dipakai sebuah app, admin memilih label lain. Mematikan atau menghapus domain hosting yang dipakai DBX ditolak sampai DBX dipindah atau dimatikan.
- **A:** `POST /api/dbx` mengembalikan `/dbx/<kode>/` di alamat panel, dijaga sesi panel biasa, tanpa tiket.
- **Yang menjaga panel di B:** host panel dan DBX bisa satu *site* (misalnya sama-sama di bawah `prodak.id`), jadi `SameSite` tidak bisa diandalkan dan cookie panel tetap terkirim. Penjaganya adalah aturan baca lintas origin di browser, pemeriksaan `Origin` di `sameOrigin`, kewajiban `application/json` di `decode`, dan `OriginPatterns` WebSocket. `sameOrigin` meloloskan permintaan tanpa header `Origin`; tes harus membuktikan browser selalu mengirimnya untuk permintaan dari host DBX, dan tidak ada endpoint GET yang mengubah data, karena GET lintas origin tetap sampai membawa cookie panel.
- **Caddy di B:** `caddy.State` mendapat `DBXDomain` yang menuju upstream panel. Sertifikatnya diterbitkan dengan cara yang sama seperti subdomain app, termasuk di belakang nginx. Di belakang Cloudflare *Proxied* berlaku batas yang sama dengan domain hosting: sertifikat bawaannya hanya mencakup satu tingkat subdomain.
- **A dan B:** respons DBX diberi CSP: skrip hanya dari origin sendiri ditambah hash skrip inline di `index.html`, yang dihitung saat container siap; gambar dan gaya dari origin sendiri, dengan gaya inline; `connect-src` hanya ke `/dbx/<kode>/`; `frame-src 'none'`; `form-action 'none'`; `frame-ancestors 'none'`. Untuk A ini tetap bisa dilewati, misalnya dengan membuka jendela panel yang satu origin.

### 5. Container dan jaringan

| Field | Nilai |
|---|---|
| Image | `t8y2/dbx@sha256:…`, dikunci di kode Runova dan dinaikkan lewat rilis Runova |
| User | `100000+id`, sama seperti app |
| Rootfs, capability, no-new-privileges, pids | Kebijakan `CreateContainer` yang ada |
| Memori | 256 MB (puncak 169 MB saat mengimpor 60 MB) |
| `/app/data`, `/tmp` | tmpfs, masing-masing 64 MB, terhitung dalam batas memori |
| Label | `runova.dbx=<user id>`, tanpa `runova.app` supaya `Reconcile` app tidak menganggapnya yatim |
| Port host | Tidak ada |

- **Data di tmpfs** (diputuskan, demi keamanan): password tidak pernah ditulis ke disk, tidak ada kuota disk atau backup baru, dan tidak ada yang perlu dibersihkan. Akibatnya riwayat dan SQL tersimpan hilang saat instance berhenti; panel mengatakannya di dekat tombol.
- **Ekspor dan impor sampai sekitar 60 MB.** Berkas ekspor ditulis ke `/app/data` lalu dibaca utuh ke RAM saat diunduh, jadi tanpa batas ini satu ekspor besar mematikan DBX. Untuk data yang lebih besar, panel mengarahkan ke ekspor dan restore Runova yang sudah ada.
- **Jaringan internal per slot** `runova-dbx-<slot>`, tanpa internet, dengan subnet tetap dan hanya berisi satu container. Jaringannya tidak dihapus saat instance berhenti. `NetIndex` berhenti di 254, sehingga `172.30.255.0/24` bebas; tiap slot memakai satu `/28` di dalamnya dan sudah tercakup `pg_hba`.
- PostgreSQL dijangkau lewat gateway jaringan itu sendiri. `host.docker.internal` milik app menunjuk gateway bridge bawaan, yang tidak punya rute dari jaringan internal.
- Port host lain yang mendengarkan di semua alamat (SSH, 80, 443) tetap terjangkau lewat gateway, sama seperti dari container app.

### 6. Koneksi PostgreSQL

- Role dan password milik pengguna, lewat jalur `dbs.Service` yang sudah ada (`owned`, `creds`). Role inilah batas sebenarnya; DBX tidak pernah mendapat role `runova`.
- `visible_databases` diisi database milik pengguna supaya semua databasenya tampil dan nama lain tidak. Ini hanya tampilan: PostgreSQL memperlihatkan nama semua database ke setiap role yang login, dan hal itu sudah berlaku hari ini dari app maupun DBeaver. Isinya tetap ditolak.
- Password role terkirim ke browser pemiliknya oleh DBX. Pemilik memang sudah bisa melihatnya lewat **Lihat password**, tetapi pembukaan DBX dicatat di Aktivitas (`db.dbx`).
- Koneksi DBX memakan `CONNECTION LIMIT` role yang juga dipakai app. Koneksi disimpan dengan `idle_disconnect_secs` 60 supaya dilepas saat tidak dipakai. Ini mengurangi, bukan mencegah: pengguna yang membuka banyak tab query tetap bisa menghabiskan jatah app-nya sendiri, tidak pernah jatah pengguna lain. Pesannya dijelaskan di dokumentasi.

### 7. Umur dan kapasitas

- Berhenti setelah 15 menit tanpa kegiatan, dan paling lama 8 jam *(usulan)*. Permintaan yang ditolak daftar izin (termasuk `/api/database-backups`) dan aliran `/api/events` serta `/api/connection/*-events` tidak dihitung sebagai kegiatan; tanpa pengecualian ini tab yang ditinggal terbuka membuat DBX menyala terus. Ekspor atau impor yang sedang berjalan dihitung.
- Setiap pengguna boleh punya satu instance. Yang menyala bersamaan paling banyak **3** per server, jadi terburuk 768 MB. Tidak dihitung ke kuota memori pengguna: kuota itu dibagi habis untuk app, dan pengguna dengan kuota penuh jadi tidak bisa membuka databasenya. Slot penuh → 503 "DBX sedang dipakai penuh. Coba lagi beberapa menit lagi."
- Saat Runova mulai, semua container dan jaringan berlabel `runova.dbx` dihapus, karena kode dan passwordnya hanya ada di memori. Saat Runova berhenti, instance ikut dihentikan.

### 8. Setelan

- Mati secara bawaan. Admin menyalakannya di **Server**; saat itu image diunduh dengan progres yang terlihat, bukan saat pengguna pertama menekan tombol.
- Setelan baru: `dbx_enabled` dan `dbx_domain` (terisi `dbx.<domain hosting>`; kosong berarti pilihan A). Batas instance, memori, dan waktu diam adalah konstanta sampai ada yang butuh mengubahnya.
- Mematikan setelan menghentikan semua instance dan menyembunyikan tombolnya.
- Image DBX tidak melewati `images_allowlist`; daftar itu untuk image pilihan pengguna, sedangkan ini dikunci oleh Runova.

### 9. Letak kode

- `internal/dbx`: siklus hidup instance, slot, pembersihan, klien login dan simpan koneksi.
- `internal/api/dbx.go`: endpoint buka, tiket, dan proxy.
- `internal/caddy`, `internal/apps/caddystate.go`, dan `internal/apps/hosting.go`: route host DBX dan label cadangan (pilihan B).
- `internal/docker`: opsi `Internal` untuk jaringan dan IP container di hasil inspect.
- `web/js/pages/databases.js`: tombol **Buka di DBX**. `web/js/pages/server.js`: setelan.
- Tidak ada migrasi skema: setelan masuk ke mekanisme `Settings` yang ada, dan instance tidak disimpan.
- Tidak ada dependensi Go baru.

## Pengujian

- **Unit:** kode milik pengguna lain dan kode asing sama-sama 404; tanpa sesi 401; cookie dan `Authorization` tidak sampai ke upstream; `Set-Cookie` tidak sampai ke browser; jalur di luar daftar izin 403, termasuk varian `..`, `%2e`, dan garis miring ganda; tiket hanya sekali, kedaluwarsa, dan terikat sesi; cookie `__Host-runova_dbx` ditolak API panel; klik bersamaan membuat satu container; database baru muncul dan yang dihapus hilang saat dibuka lagi; slot penuh; waktu diam, termasuk tab yang ditinggal terbuka; unggahan di atas batas ditolak; koneksi panjang putus setelah logout.
- **Caddy:** host DBX menuju Runova, bentrok domain ditolak, dan host DBX tidak melayani panel maupun API-nya.
- **Fake engine:** spec container dan jaringan internal; pembersihan saat mulai; `Reconcile` app tidak menyentuh container DBX.
- **Integrasi (CI):** DBX dan PostgreSQL nyata: buka, query, dan ditolak saat ke database pengguna lain, container app, dan internet; `/app/data` di tmpfs; jumlah koneksi PostgreSQL.
- **Panel (Playwright):** tombol, koneksi terlihat, tidak ada pelanggaran CSP, tidak ada permintaan ke host lain.
- **System test:** dengan `ufw` aktif di Ubuntu 26.04.

## Tahapan

1. **Uji lanjutan:** selesai 2026-12-23, hasilnya di atas.
2. `internal/docker` dan `internal/dbx` dengan tes.
3. Proxy, tiket, route Caddy, dan setelan.
4. Panel, dokumentasi dua bahasa, dan CHANGELOG.

## Keputusan atas pertanyaan awal

1. **Alamat:** menumpang di domain hosting yang terdaftar, misalnya `dbx.porto.devkriyanesia.my.id`. Path di domain panel hanya untuk server tanpa domain hosting (bagian 4).
2. **Tampilan:** tab baru.
3. **Riwayat dan SQL tersimpan:** hilang saat DBX berhenti, demi keamanan.
4. **Instance:** satu DBX per pengguna, berisi semua databasenya; batas 3 yang menyala bersamaan tetap dan tidak dihitung ke kuota.
5. **Database pengguna lain:** tidak bisa diakses. Namanya disembunyikan dari tampilan, walau PostgreSQL tetap memperlihatkannya lewat SQL.
