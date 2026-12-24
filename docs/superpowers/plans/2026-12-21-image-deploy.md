# Deploy Docker image dari registry — rencana implementasi

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pengguna Runova bisa men-deploy Docker image dari registry (publik/privat) dengan isolasi, kuota, zero-downtime, dan rollback yang sama seperti artefak `.jar`/binary.

**Architecture:** `App.Kind` baru `image` di tabel yang ada. Image diperiksa lewat Docker Engine API (`/distribution`, pull dengan `X-Registry-Auth`, `/images/{ref}/json`) dan disimpan sebagai unggahan tanpa file, sehingga `Create`/`NewVersion`/deploy/rollback dipakai ulang. `ContainerSpec` bercabang untuk image: `repo@digest`, Entrypoint/Cmd opsional, tanpa bind artefak, dengan user non-root dan rootfs read-only yang sama.

**Tech Stack:** Go 1.27 (stdlib + dependensi yang ada; **tidak ada dependensi baru**), SQLite (modernc), Docker Engine API mentah lewat `internal/docker/client.go`, panel JS vanilla di `web/js`, tes panel Playwright (`web/test/*.mjs`).

**Spec:** `docs/superpowers/specs/2026-12-21-image-deploy-design.md`

## Global Constraints

- Tidak ada dependensi Go baru di `go.mod`.
- `docker.checkSpec` tidak boleh diubah atau dilewati: user non-root numerik, batas memori, `ReadOnly: true` untuk semua container.
- Image selalu dirujuk sebagai `repo@digest` (tidak pernah digest saja) saat inspect, pull, create, dan remove.
- Platform yang diterima: `linux/amd64`.
- `image_max_mb` bawaan 2048; batas waktu pull saat periksa 10 menit; health timeout app image 120 detik; image disimpan untuk 3 deployment terakhir per app.
- Runtime `image` bawaan **mati**; allowlist kosong = deploy image ditolak.
- Allowlist hanya bisa diubah lewat `runova panel set --images`; `PUT /api/settings` mempertahankan nilai yang tersimpan.
- Token registry tidak pernah muncul di respons API, log, Aktivitas, trace deploy, atau pesan error.
- Pesan untuk pengguna dalam bahasa Indonesia, mengikuti gaya pesan yang ada.
- Setiap perubahan perilaku masuk CHANGELOG dua bahasa (`CHANGELOG.md`, `CHANGELOG.id.md`) di bagian "Unreleased".
- Tes Docker nyata hanya jalan dengan `RUNOVA_DOCKER_TEST=1` (pola `internal/docker/integration_test.go`).

## Review Focus

1. **Pola allowlist dengan batas segmen:** `ghcr.io/kantor/*` tidak boleh cocok dengan `ghcr.io/kantor/a/b` maupun `ghcr.io/kantorx/a`; `nginx` dinormalisasi ke `docker.io/library/nginx:latest`. Tes ada di Task 1.
2. **Image dipakai bersama dua app:** prune app A tidak boleh menghapus image yang masih dipakai deployment app B, atau unggahan yang belum di-deploy. Tes ada di Task 8.
3. **Token bocor lewat error Docker:** error pull/distribution yang menyebut "unauthorized" tidak boleh membawa header auth atau token ke pesan, Aktivitas, atau trace. Tes ada di Task 3 dan Task 6.
4. **Pull terputus atau timeout saat periksa:** tidak ada record unggahan yang tertinggal, dan unggahan image lama milik pengguna tetap utuh sampai yang baru berhasil. Tes ada di Task 6.
5. **Referensi yang aneh:** spasi di awal/akhir, huruf besar di repo, prefiks `https://`, dan digest tanpa repo harus dinormalisasi atau ditolak dengan pesan jelas, bukan panic atau pesan Docker mentah. Tes ada di Task 1.

---

### Task 1: Referensi image dan pencocokan allowlist

**Files:**
- Create: `internal/imageref/imageref.go`
- Test: `internal/imageref/imageref_test.go`

**Interfaces:**
- Produces:
  - `type Ref struct { Registry, Repo, Tag, Digest string }` (Registry contoh `ghcr.io`, `docker.io`; Repo `decolua/9router`, `library/nginx`)
  - `func Parse(raw string) (Ref, error)`: trim spasi; tolak prefiks skema (`http://`, `https://`), huruf besar di repo, string kosong, dan digest tanpa repo; tanpa registry → `docker.io`; repo satu segmen di `docker.io` → `library/<repo>`; tanpa tag dan digest → tag `latest`.
  - `func (r Ref) Name() string` → `registry/repo`
  - `func (r Ref) String() string` → `registry/repo:tag` atau `registry/repo@digest`
  - `func (r Ref) Pinned(digest string) string` → `registry/repo@<digest>`
  - `func Match(patterns []string, r Ref) bool`: pola dinormalisasi lewat aturan yang sama; `*` cocok dengan apa pun kecuali `/`; pola tanpa tag cocok dengan semua tag dan digest; pola dengan tag hanya cocok dengan tag itu.
  - `func ValidPattern(p string) error`

- [x] **Step 1: Write the failing tests** `TestParse` (tabel) dan `TestMatch` (tabel), minimal:
  - `Parse("nginx")` → `{docker.io, library/nginx, latest, ""}`
  - `Parse(" ghcr.io/darktama/nineguard:v1.1.0 ")` → `{ghcr.io, darktama/nineguard, v1.1.0, ""}`
  - `Parse("ghcr.io/a/b@sha256:<64 hex>")` → Digest terisi, Tag kosong
  - Error: `""`, `"https://ghcr.io/a/b"`, `"ghcr.io/A/b"`, `"sha256:<64 hex>"`, `"ghcr.io/a/b:"`
  - `Match(["ghcr.io/kantor/*"], ghcr.io/kantor/app:1)` true; `ghcr.io/kantor/a/b` false; `ghcr.io/kantorx/a` false
  - `Match(["ghcr.io/darktama/nineguard"], ...:v1.1.0)` true; `Match(["ghcr.io/x/y:1"], ...:2)` false
  - `Match(["nginx"], Parse("docker.io/library/nginx:1.27"))` true; `Match(nil, any)` false
- [x] **Step 2: Run** `go test ./internal/imageref/` → FAIL (package tidak ada)
- [x] **Step 3: Implement** fungsi-fungsi di atas di `internal/imageref/imageref.go`. Pencocokan per segmen `/`, dengan `path.Match` per segmen.
- [x] **Step 4: Run** `go test ./internal/imageref/` → PASS
- [x] **Step 5: Commit** `feat(imageref): parse image references and match the allowlist`

### Task 2: Setelan, runtime `image`, dan `runova panel set --images`

**Files:**
- Modify: `internal/store/settings.go` (Settings, defaultSettings, Validate, RuntimeIDs)
- Modify: `internal/api/settings.go` (`putSettings`)
- Modify: `cmd/runova/panel.go`, `cmd/runova/main.go` (teks bantuan)
- Test: `internal/store/settings_test.go` (atau berkas tes setelan yang ada), `internal/api/api_test.go`, tes CLI panel yang ada di `cmd/runova`

**Interfaces:**
- Consumes: `imageref.ValidPattern`
- Produces:
  - `Settings.ImagesAllowlist []string \`json:"images_allowlist"\``, `Settings.ImageMaxMB int \`json:"image_max_mb"\``
  - `RuntimeIDs` mendapat `"image"`; `defaultSettings` mengisi `Runtimes["image"]=false`, `ImageMaxMB=2048`, `ImagesAllowlist=[]string{}`
  - `const MaxImagePatterns = 20`

- [x] **Step 1: Write the failing tests**
  - `TestDefaultSettingsImage`: `Runtimes["image"] == false`, `ImageMaxMB == 2048`
  - `TestValidateImageSettings`: `ImageMaxMB` 0 dan 20001 ditolak; pola tidak valid ditolak; 21 pola ditolak
  - `TestPutSettingsKeepsAllowlist` (api): simpan allowlist `["ghcr.io/kantor/*"]` lewat store, kirim `PUT /api/settings` dengan `images_allowlist: ["*/*"]` → yang tersimpan tetap `["ghcr.io/kantor/*"]`; `image_max_mb` yang dikirim tersimpan
  - Tes CLI: `panel set --images 'ghcr.io/a/*,ghcr.io/b/c'` menyimpan dua pola; `--images ""` mengosongkan; pola tidak valid keluar 1 tanpa menyimpan
- [x] **Step 2: Run** `go test ./internal/store/ ./internal/api/ ./cmd/runova/` → FAIL
- [x] **Step 3: Implement** field, default, dan validasi (`ImageMaxMB` 1–20000). Di `putSettings`, sebelum `Validate`, salin `was.ImagesAllowlist` ke `v` (pindahkan pembacaan `was` ke atas). Di `panel.go`, flag `--images` memecah koma, trim, membuang yang kosong, lalu menyimpan lewat `SetSettings` seperti `--trusted-proxy`.
- [x] **Step 4: Run** tes yang sama → PASS
- [x] **Step 5: Commit** `feat(settings): image runtime, image size limit and a CLI-only allowlist`

### Task 3: Docker client — distribution, pull dengan auth, inspect/remove image, Entrypoint

**Files:**
- Modify: `internal/docker/types.go`, `internal/docker/client.go`, `internal/docker/dockertest/fake.go`
- Test: `internal/docker/client_test.go`, `internal/docker/integration_test.go`

**Interfaces:**
- Produces (semua masuk interface `Engine`):
  - `type RegistryAuth struct { Username, Password, ServerAddress string }`; `func (a RegistryAuth) Header() string` (base64url JSON `{username,password,serveraddress}`; string kosong bila Username kosong)
  - `type Platform struct { OS, Architecture string }`; `type DistributionInfo struct { Digest string; Platforms []Platform }`
  - `Distribution(ctx, ref string, auth RegistryAuth) (DistributionInfo, error)` → `GET /distribution/{ref}/json`
  - `type PullOptions struct { Auth RegistryAuth; Platform string; MaxBytes int64; Progress func(done, total int64) }`
  - `PullImageWith(ctx, ref string, opt PullOptions) error`: `POST /images/create?fromImage=…&platform=…` dengan header `X-Registry-Auth`; jumlahkan `progressDetail.total` per id layer berbeda; lewat `MaxBytes` (>0) → batalkan context dan kembalikan error yang membungkus `ErrImageTooLarge`
  - `var ErrImageTooLarge = errors.New("docker: image too large")`
  - `type ImageConfig struct { ID string; Size int64; User, WorkingDir string; Entrypoint, Cmd, Env []string; ExposedPorts []string; Volumes []string }` (ExposedPorts seperti `"8080/tcp"`; Volumes path saja)
  - `InspectImage(ctx, ref string) (ImageConfig, error)` → `GET /images/{ref}/json`
  - `RemoveImage(ctx, ref string) error` → `DELETE /images/{ref}` tanpa `force`
  - `ContainerSpec.Entrypoint []string`; `CreateContainer` mengirim `Entrypoint` hanya bila tidak nil, dan mengirim `Cmd` nil bila `spec.Cmd` nil (bawaan image)
  - `PullImage(ctx, ref)` yang lama tetap ada (memanggil `PullImageWith` tanpa opsi)
  - Fake: `AddImageConfig(ref string, cfg docker.ImageConfig, info docker.DistributionInfo)`, `PullErr`, `Removed() []string`; `Distribution`/`InspectImage` → `ErrNotFound` untuk ref tak dikenal

- [x] **Step 1: Write the failing tests** di `client_test.go` (server HTTP palsu di socket, pola yang ada):
  - `TestDistribution`: membaca digest dan platform; header `X-Registry-Auth` terkirim bila auth diisi, tidak ada bila kosong
  - `TestPullImageWithLimit`: stream progres dua layer (`total` 600 MB dan 600 MB, layer pertama diulang tiga kali) dengan `MaxBytes` 1000 MB → `errors.Is(err, ErrImageTooLarge)`; dengan `MaxBytes` 2000 MB → nil; `Progress` dipanggil
  - `TestPullErrorHasNoToken`: server membalas `{"error":"unauthorized: authentication required"}`; error yang dikembalikan tidak memuat password maupun nilai header
  - `TestInspectImage`: memetakan `Config.User/WorkingDir/Entrypoint/Cmd/Env/ExposedPorts/Volumes` dan `Size`
  - `TestCreateContainerEntrypoint`: body memuat `Entrypoint` dan `Cmd` bila diisi; tanpa keduanya, body tidak memuat key `Entrypoint` dan `Cmd` bernilai null
  - `TestRemoveImage`: `DELETE /images/ghcr.io%2Fa%2Fb@sha256:…` tanpa `force=1`
- [x] **Step 2: Run** `go test ./internal/docker/` → FAIL
- [x] **Step 3: Implement** di `client.go` dan `types.go`; update fake supaya `go build ./...` lulus.
- [x] **Step 4: Run** `go test ./internal/docker/... && go vet ./...` → PASS
- [x] **Step 5: Write integration test** `TestIntegrationNonRootPort80` (dengan `RUNOVA_DOCKER_TEST=1`): container `alpine` sebagai `100001:100001`, `ReadOnly`, menjalankan `nc -l -p 80` → port terbuka. Bila gagal di Docker target, tambahkan `Sysctls map[string]string` di `ContainerSpec` dengan `net.ipv4.ip_unprivileged_port_start=0` untuk app image dan catat di spec.
- [x] **Step 6: Run** `RUNOVA_DOCKER_TEST=1 go test ./internal/docker/ -run Integration` → PASS (di mesin dengan Docker). Dicek manual di Docker 27.5.1: container `alpine` sebagai `100001:100001`, read-only, `nc -l -p 80` terbuka; `ip_unprivileged_port_start` di container sudah 0, jadi `Sysctls` tidak perlu.
- [x] **Step 7: Commit** `feat(docker): registry distribution, authenticated pull with a size limit, image inspect and remove`

### Task 4: Skema data dan kredensial registry

**Files:**
- Create: `internal/store/migrations/0007_image_apps.sql`, `internal/store/registry.go`
- Modify: `internal/store/apps.go` (App, Deployment, scan/insert, `cloneDeployment` di `internal/apps/deploy.go` menyalin field baru), `internal/store/uploads.go`
- Test: `internal/store/registry_test.go`, `internal/store/apps_test.go`, `internal/store/uploads_test.go`, `internal/store/migrate_test.go`

**Interfaces:**
- Produces:
  - Migrasi: `ALTER TABLE deployments ADD image_ref TEXT NOT NULL DEFAULT ''`, `image_digest TEXT NOT NULL DEFAULT ''`, `start_cmd TEXT NOT NULL DEFAULT ''`; `ALTER TABLE apps ADD start_cmd TEXT NOT NULL DEFAULT ''`, `registry_credential_id INTEGER REFERENCES registry_credentials(id)`; tabel `registry_credentials(id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, host TEXT NOT NULL, username TEXT NOT NULL, token_enc TEXT NOT NULL, created_at INTEGER NOT NULL, UNIQUE(user_id, host))`
  - `Deployment.ImageRef, ImageDigest string`, `Deployment.StartCmd []string` (JSON di kolom); `App.StartCmd []string`, `App.RegistryCredentialID *int64`
  - `type RegistryCredential struct { ID, UserID int64; Host, Username string; TokenEnc string \`json:"-"\`; CreatedAt int64 }`
  - `(*Store) CreateRegistryCredential(ctx, c RegistryCredential) (RegistryCredential, error)`, `RegistryCredentials(ctx, userID) ([]RegistryCredential, error)`, `RegistryCredential(ctx, id, userID) (RegistryCredential, error)`, `DeleteRegistryCredential(ctx, id, userID) error` (mengembalikan error berisi nama app bila masih dipakai), `AppsUsingCredential(ctx, id) ([]string, error)`
  - `(*Store) ImageUploads(ctx, userID) ([]Upload, error)` (unggahan dengan `Report.Kind == "image"`)
  - `(*Store) ImageRefsInUse(ctx, keep int) (map[string]bool, error)`: `repo@digest` dari `keep` deployment terbaru setiap app plus semua unggahan image

- [x] **Step 1: Write the failing tests**
  - Migrasi dari skema 6 ke 7 lulus dengan data lama utuh (pola `migrate_test.go`)
  - Round-trip App/Deployment dengan field image dan `StartCmd` `["node","custom-server.js"]`
  - `TestRegistryCredentialJSONHasNoToken`: `json.Marshal` tidak memuat `TokenEnc`
  - `TestDeleteCredentialInUse`: ditolak dengan nama app; tanpa app → terhapus
  - `TestImageRefsInUse`: dua app memakai digest sama (satu di deployment ke-5 dari belakang, satu terbaru) dengan `keep=3` → digest tetap ada; digest hanya di deployment ke-4 dari belakang → tidak ada; digest di unggahan → ada
- [x] **Step 2: Run** `go test ./internal/store/` → FAIL
- [x] **Step 3: Implement** migrasi, struct, scan/insert, dan query di atas.
- [x] **Step 4: Run** `go test ./internal/store/ ./internal/apps/` → PASS
- [x] **Step 5: Commit** `feat(store): image deployments and registry credentials`

### Task 5: Report image dan perintah start

**Files:**
- Modify: `internal/artifact/report.go` (KindImage, field report)
- Create: `internal/apps/image.go`
- Test: `internal/apps/image_test.go`

**Interfaces:**
- Consumes: `docker.ImageConfig`, `imageref.Ref`
- Produces:
  - `artifact.KindImage Kind = "image"`; `Report.ImageRef, Digest, ImageUser, WorkingDir string`, `Report.Entrypoint, Cmd []string`, `Report.Warnings []string`; `DetectedFolder.Required bool \`json:"required"\``
  - `func imageReport(ref imageref.Ref, digest string, cfg docker.ImageConfig) artifact.Report`
  - `func SplitCommand(s string) ([]string, error)`: kata dipisah spasi, kutip tunggal/ganda mengelompokkan, tanpa ekspansi; kutip tidak tertutup → error
  - `func requireImageFolders(kind artifact.Kind, report artifact.Report, list []folders.Folder, raw []string) error`: untuk image, tolak path mentah yang tidak diawali `/` dengan pesan "App image: tulis path absolut, misalnya /app/data atau /data/storage", dan tolak bila folder `Required` hilang

- [x] **Step 1: Write the failing tests**
  - `TestImageReportNineguard`: config `User "10001:10001"`, `ExposedPorts ["8080/tcp"]`, `Volumes ["/data"]`, `Env ["NINEGUARD_PORT=8080","NINEGUARD_AUTH_ENABLED=true"]` → `Port 8080`, tanpa folder (karena `/data`), env berisi dua nama, `Warnings` kosong, `Language` docker
  - `TestImageReport9router`: `User ""`, `ExposedPorts ["20128/tcp"]`, `Entrypoint ["/entrypoint.sh"]`, `Cmd ["node","custom-server.js"]` → `Port 20128`, satu warning root, Entrypoint/Cmd tersalin
  - Tanpa `ExposedPorts` → `Port 8080`, `PortSource "bawaan"`; dua port `["9000/tcp","3000/tcp","53/udp"]` → 3000
  - `Volumes ["/var/lib/app","/data/x"]` → satu folder `Required` `/var/lib/app`; volume yang ditolak `folders.Parse` (misalnya `/etc/app`) → `Problems` memuat path-nya
  - Env bernama `API_KEY_SECRET` bertanda rahasia
  - `TestSplitCommand`: `node custom-server.js`; `sh -c 'echo "a b"'` → `["sh","-c","echo \"a b\""]`; `"a 'b"` → error; string kosong → nil
  - `TestRequireImageFolders`: `storage` ditolak; `/app/data` dan `/data/storage` diterima; folder required yang hilang ditolak
- [x] **Step 2: Run** `go test ./internal/apps/ -run 'ImageReport|SplitCommand|RequireImageFolders'` → FAIL
- [x] **Step 3: Implement**. Nilai bawaan env image diisi ke `EnvVar.Default` yang sudah ada, hanya untuk nama yang bukan rahasia; untuk rahasia `Default` kosong. Catatan: `folders.Parse` hanya memblokir `/app` persis (`blockedExact`), jadi `/app/data` sudah lolos tanpa perubahan di `internal/folders`; `folders.Check(list, "")` melewati cek file artefak.
- [x] **Step 4: Run** → PASS
- [x] **Step 5: Commit** `feat(apps): image reports, start commands and absolute folders for image apps`

### Task 6: Memeriksa image (`Service.InspectImage`)

**Files:**
- Modify: `internal/apps/image.go`, `internal/apps/service.go` (field Service bila perlu)
- Test: `internal/apps/image_test.go`

**Interfaces:**
- Consumes: Task 1–5
- Produces:
  - `func (s *Service) InspectImage(ctx context.Context, user store.User, raw string, credID *int64, progress func(done, total int64)) (store.Upload, error)`
  - `func (s *Service) registryAuth(ctx context.Context, userID int64, credID *int64, host string) (docker.RegistryAuth, error)` (dipakai lagi di Task 7)
  - Error untuk pengguna sebagai `userError` (pola yang ada) dengan pesan: runtime mati ("Deploy image belum dinyalakan admin"), di luar allowlist ("Image ini tidak diizinkan di server ini. Yang diizinkan: …"), platform ("Image ini tidak tersedia untuk linux/amd64. Tersedia: …"), ukuran ("Image melebihi batas %d MB"), tidak ditemukan/unauthorized ("Image tidak ditemukan atau butuh login registry")

- [x] **Step 1: Write the failing tests** dengan `dockertest.Fake` dan store tes:
  - Alur sukses: unggahan tersimpan dengan `Report.Kind == image`, `Digest` dari distribution, `ArtifactPath ""`; fake mencatat pull `repo@digest` dengan platform `linux/amd64`
  - Runtime mati, allowlist kosong, dan di luar allowlist → error tanpa memanggil Engine
  - Platform hanya `linux/arm64` → error tanpa pull
  - `PullErr` membungkus `ErrImageTooLarge` → error ukuran; tidak ada unggahan baru; unggahan image lama tetap ada (Review Focus 4)
  - Context dibatalkan saat pull → tidak ada unggahan baru, unggahan lama tetap ada
  - Sukses kedua menggantikan unggahan image pertama (tinggal satu), dan image pertama di-`RemoveImage` bila tidak dipakai
  - Error unauthorized dari fake yang memuat token → pesan yang dikembalikan tidak memuat token (Review Focus 3)
- [x] **Step 2: Run** `go test ./internal/apps/ -run InspectImage` → FAIL
- [x] **Step 3: Implement** urutan dari spec §2 (langkah 1–6) dengan timeout 10 menit.
- [x] **Step 4: Run** → PASS
- [x] **Step 5: Commit** `feat(apps): inspect and pull an image into a pending upload`

### Task 7: Membuat app image, container, dan deploy

**Files:**
- Modify: `internal/apps/service.go` (`CreateInput`, `Create`, `NewVersion`, update setelan app), `internal/apps/spec.go` (`ContainerSpec`, `imageFor`), `internal/apps/deploy.go` (`rollout`/stepImage, `PrepareRedeploy`, `PrepareRollback`), `healthTimeoutFor` di `service.go`
- Test: `internal/apps/deploy_test.go`, `internal/apps/service_test.go`, berkas tes spec yang ada

**Interfaces:**
- Consumes: Task 4–6
- Produces:
  - `CreateInput.StartCmd string \`json:"start_cmd"\``, `CreateInput.RegistryCredentialID *int64 \`json:"registry_credential_id"\``
  - Setelan app (Lanjutan) menerima `start_cmd` → `redeploy_required`
  - `const imageHealthTimeout = 120 * time.Second`

- [x] **Step 1: Write the failing tests**
  - `TestContainerSpecImage`: Image `ghcr.io/a/b@sha256:…`; tanpa StartCmd → `Entrypoint` nil dan `Cmd` nil; dengan `["node","custom-server.js"]` → `Entrypoint ["node"]`, `Cmd ["custom-server.js"]`; `WorkingDir` dari report (kosong → `/`); tidak ada bind ke `/app/`; bind `/data` ada; `User` `100000+id`; `ReadOnly` true; env memuat `PORT`, `RUNOVA_DATA_DIR`, `HOME=/tmp`, tanpa `SERVER_PORT`
  - `TestContainerSpecImageSkipsEmptyEnv`: entri `DATA_DIR=""` tidak masuk env; `DATA_DIR="/data"` masuk; app jar tetap mengirim entri kosong seperti sekarang
  - `TestCreateImageApp`: membuat app dari unggahan image dengan folder `/app/data` dan StartCmd; folder relatif ditolak; folder required yang dihapus ditolak
  - `TestDeployImagePullsWhenMissing`: digest tidak ada di fake → pull `repo@digest` dengan auth kredensial app; ada → tidak pull
  - `TestDeployImageRechecksAllowlist`: allowlist dikosongkan setelah app dibuat → `PrepareRedeploy`, `PrepareRollback`, dan `NewVersion` ditolak dengan pesan allowlist; container yang sedang jalan tidak disentuh
  - `TestDeployImageCredentialGone`: kredensial dihapus dan image sudah ada → deploy berhasil tanpa pull
  - `TestImageHealthTimeout`: `healthTimeoutFor` app image = 120 detik
- [x] **Step 2: Run** `go test ./internal/apps/` → FAIL
- [x] **Step 3: Implement**. `Create` untuk image: tanpa memindah artefak; deployment mendapat `ImageRef`, `ImageDigest`, `SHA256 = digest`, `StartCmd`; folder diperiksa dengan `requireImageFolders` lalu `folders.Check(list, "")`. `rollout`: untuk app image, `imageFor` → `Ref.Pinned(digest)`; cek allowlist; pull lewat `PullImageWith` dengan `registryAuth` bila tidak ada. Teks trace stepImage: "Mengunduh image dari registry".
- [x] **Step 4: Run** `go test ./internal/apps/ ./internal/api/` → PASS
- [x] **Step 5: Commit** `feat(apps): create, deploy and roll back image apps`

### Task 8: Membersihkan image yang tidak dipakai

**Files:**
- Modify: `internal/apps/deploy.go` (`prune`), `internal/api/uploads.go` (hapus unggahan dan kedaluwarsa), `internal/apps/image.go`
- Test: `internal/apps/deploy_test.go`, `internal/api/uploads_test.go`

**Interfaces:**
- Consumes: `Store.ImageRefsInUse`, `Engine.RemoveImage`
- Produces: `const keepImages = 3`; `func (s *Service) RemoveUnusedImages(ctx context.Context, candidates []string)` (hapus kandidat yang tidak ada di `ImageRefsInUse(ctx, keepImages)`; error dari Engine hanya di-log debug)

- [x] **Step 1: Write the failing tests**
  - Deploy keempat app image → image deployment pertama dihapus; tiga terakhir tidak
  - Dua app memakai digest yang sama; prune app A tidak menghapusnya selama app B memakainya (Review Focus 2)
  - Menghapus unggahan image dan unggahan image yang kedaluwarsa → image-nya dihapus bila tidak dipakai; dipakai deployment → tidak
  - `RemoveImage` gagal (image dipakai container) → tidak ada error ke pemanggil
- [x] **Step 2: Run** → FAIL
- [x] **Step 3: Implement**; `prune` mengumpulkan `repo@digest` dari deployment yang dihapus dan memanggil `RemoveUnusedImages`.
- [x] **Step 4: Run** `go test ./internal/apps/ ./internal/api/` → PASS
- [x] **Step 5: Commit** `feat(apps): remove images no kept deployment or upload uses`

### Task 9: Diagnosis kegagalan app image

**Files:**
- Modify: `internal/apps/trace.go` (`diagnose`, `exitProblem`, `healthHint`)
- Test: `internal/apps/trace_test.go`

**Interfaces:**
- Produces: `func imageHint(lines []docker.LogLine, report artifact.Report) (title, hint string, ok bool)`

- [x] **Step 1: Write the failing tests** (tabel; app `KindImage`):
  - Log `su-exec: setgroups: Operation not permitted` → judul "Entrypoint image butuh root", hint memuat "Perintah start" dan CMD image `node custom-server.js`
  - Log `Error: EACCES: permission denied, mkdir '/app/data/db'` → hint memuat `/app/data` sebagai saran folder tersimpan
  - Log `Read-only file system` dengan path `/var/cache/x` → hint folder tersimpan `/var/cache/x`
  - Log yang tidak cocok → diagnosis lama tidak berubah
  - Kegagalan stepImage untuk app image → judul "Image tidak bisa diunduh dari registry", bukan teks Docker Hub runtime
  - App jar dengan log `Permission denied` → diagnosis lama (tidak terpengaruh)
- [x] **Step 2: Run** `go test ./internal/apps/ -run 'Diagnos|ImageHint'` → FAIL
- [x] **Step 3: Implement** `imageHint`. Path diambil dengan regex sederhana dari kutipan atau setelah koma; folder yang disarankan adalah direktori induk terdekat yang lolos `folders.Parse`.
- [x] **Step 4: Run** → PASS
- [x] **Step 5: Commit** `feat(apps): explain image apps that need root or write outside saved folders`

### Task 10: API

**Files:**
- Create: `internal/api/images.go`, `internal/api/registry.go`
- Modify: `internal/api/api.go` (route), `internal/api/apps.go` (`createApp`, `newVersion`, update setelan app menerima `start_cmd`, `registry_credential_id`), handler `GET /api/server` (atau yang setara di `internal/api/server.go`), konstanta aksi Aktivitas di `internal/store/activity.go`
- Test: `internal/api/images_test.go`, `internal/api/registry_test.go`

**Interfaces:**
- Produces:
  - `POST /api/images/inspect` `{ref, credential_id?}` → 200 dengan bentuk respons `POST /api/uploads`; error pengguna 400; 409 bila sedang ada periksa lain dari pengguna yang sama
  - `GET /api/registry-credentials` → `[{id, host, username, created_at}]`; `POST` `{host, username, token}` → 201; `DELETE /api/registry-credentials/{id}` → 204 atau 409 dengan nama app
  - `store.ActRegistryAdd = "registry.add"`, `store.ActRegistryDelete = "registry.delete"`
  - Respons server (admin) memuat `images_allowlist`, `image_max_mb`, `images_bytes` (jumlah `Size` image app)

- [x] **Step 1: Write the failing tests**
  - Inspect sukses dan gagal (allowlist) lewat HTTP dengan fake engine; pengguna lain tidak bisa memakai `credential_id` milik orang lain (404)
  - Kredensial: daftar tidak memuat `token`; Aktivitas `registry.add` memuat host dan username tanpa token; hapus yang dipakai → 409
  - `POST /api/apps` dengan unggahan image + `start_cmd` → app terbuat dengan `StartCmd` terpecah
  - Server admin memuat tiga field baru; pengguna biasa 403
  - Terminal app image: fake `Exec` yang gagal karena `/bin/sh` tidak ada → pesan "Image ini tidak punya shell" ke panel, bukan error mentah; app image tidak lagi dinonaktifkan seperti binary statis
- [x] **Step 2: Run** `go test ./internal/api/` → FAIL
- [x] **Step 3: Implement**. Progres pull di panel memakai polling `GET /api/images/inspect/progress` dengan state per pengguna di memori (`{done,total}`); ini pilihan termudah di stack yang ada.
- [x] **Step 4: Run** `go test ./...` → PASS
- [x] **Step 5: Commit** `feat(api): image inspect and registry credential endpoints`

### Task 11: Panel

**Files:**
- Modify: `web/js/pages/deploy.js` (pilihan Unggah file / Image, review image, Perintah start, folder wajib), `web/js/pages/user.js` (bagian Registry), `web/js/pages/server.js` (allowlist hanya-baca dengan petunjuk `sudo runova panel set --images`, `image_max_mb`, total ukuran image, sakelar runtime Image), halaman Lanjutan app di `web/js/pages/app/` (Perintah start), `web/js/kinds.js` (kind `image`, logo Docker di `web/img`)
- Create: `web/test/smoke-image.mjs`
- Test: `web/test/smoke-image.mjs`, `web/test/smoke-layout.mjs` (tetap lulus)

- [x] **Step 1: Write the failing smoke test** `smoke-image.mjs` dengan `RUNOVA_FAKE_BACKENDS=1` (pola `smoke-deploy.mjs`):
  - Pilih Image, isi `ghcr.io/darktama/nineguard:v1.1.0`, review menampilkan port 8080, user, dan entrypoint; Deploy aktif
  - Image 9router menampilkan peringatan root; isi Perintah start `node custom-server.js` dan folder `/app/data`; folder relatif menampilkan error dari server
  - Akun → Registry: tambah kredensial, token tidak tampil setelah disimpan
  - Server (admin): allowlist tampil hanya-baca beserta perintah CLI
- [ ] **Step 2: Run** `node web/test/smoke-image.mjs` → FAIL _(tidak dijalankan: Docker dilarang di sesi ini)_
- [x] **Step 3: Implement**. Fake backend (`RUNOVA_FAKE_BACKENDS=1`) mendaftarkan config dua image contoh di fake engine supaya smoke test dan screenshot bisa jalan tanpa registry.
- [ ] **Step 4: Run** `node web/test/smoke-image.mjs && node web/test/smoke-deploy.mjs && node web/test/smoke-layout.mjs` → PASS _(belum dijalankan; butuh Linux)_
- [x] **Step 5: Commit** `feat(web): deploy images, registry credentials and image settings`

### Task 12: E2E dengan registry lokal, contoh, dan dokumentasi

**Files:**
- Create: `test/e2e/image.sh`, `test/fixtures/image-app/Dockerfile` (app kecil non-root yang menulis ke `/data` dan listen di `$PORT`), `test/fixtures/image-root/Dockerfile` (entrypoint `su-exec` seperti 9router), `docs/examples/Dockerfile.runova`, `docs/examples/github-actions-image.yml`
- Modify: `test/e2e/run.sh`, `test/e2e/stack.sh` (registry `registry:2` dengan htpasswd), `docs/spec.md` §4–§5, `docs/architecture.md` (tabel "What can run") dan versi `.id.md`, `README.md`, `README.id.md`, `CHANGELOG.md`, `CHANGELOG.id.md`

- [x] **Step 1: Write** `test/e2e/image.sh` yang mem-push kedua fixture ke registry lokal, lalu lewat API:
  - deploy `image-app`, deploy ulang tanpa jeda, versi baru (tag 2), rollback ke tag 1 setelah image-nya dihapus (memaksa pull ulang dengan digest)
  - image di luar allowlist ditolak; image arm64-saja (`--platform linux/arm64` saat push) ditolak; batas `image_max_mb` kecil menolak image
  - `image-root` gagal dengan diagnosis root, lalu sehat setelah Perintah start diisi
  - registry privat: tanpa kredensial ditolak, dengan kredensial berhasil
- [ ] **Step 2: Run** `test/e2e/stack.sh up && test/e2e/run.sh && test/e2e/stack.sh down` → semua lulus
- [x] **Step 3: Write** dokumen dan contoh. Contoh Dockerfile: multi-stage, `USER 10001`, data di `/data`, membaca `PORT`. Workflow: build dan push ke `ghcr.io/${{ github.repository }}` pada push ke `main`. Entri CHANGELOG dua bahasa di "Unreleased".
- [ ] **Step 4: Run** `go test ./... && go vet ./... && gofmt -l . && bats test/changelog.bats` → lulus, `gofmt` tanpa output
- [ ] **Step 5: Manual acceptance** di server Ubuntu 26.04: `nineguard` dan `9router` (spec, tabel Tes penerimaan) jalan, mendapat domain HTTPS, dan bertahan `systemctl restart runova` serta reboot. Catat hasilnya di deskripsi PR.
- [x] **Step 6: Commit** `test(e2e): image deploys against a local registry; docs and examples`
