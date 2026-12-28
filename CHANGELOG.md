# Changelog

All notable changes to Runova. Versions follow [semantic versioning](https://semver.org/); the newest is on top. Indonesian: [CHANGELOG.id.md](CHANGELOG.id.md).

Upgrade any server with `sudo runova update` (servers on 0.2.0 or older: run the `curl … get.sh | sudo bash` command once). Database schema changes are migrated automatically after a backup (`runova.db.bak-v<N>-*`); `sudo runova rollback` returns to the previous version and its database.

## [0.9.0] - 2026-12-28

### Added
- The installer supports Ubuntu Server 24.04 LTS with PostgreSQL 16 from apt. Ubuntu 26.04 LTS continues to use PostgreSQL 18 from apt.
- On a fresh server, Runova sets up and enables shared PostgreSQL Docker if the host PostgreSQL package is unavailable. Use `--postgres-docker` to choose Docker at install time even when apt has the package.
- Apply patches to managed PostgreSQL Docker 18 with `sudo runova db update-postgres`. Runova uses the existing data volume and endpoint, and restores the previous container if the replacement fails its readiness checks.

## [0.8.1] - 2026-12-25

### Changed
- Pages use the full width of the window; dashboard cards in one row have the same height.
- Inputs, buttons and cards are white on a slightly darker background in light mode, and one step lighter than the background in dark mode. Hovering an app card no longer blends it into the page.
- On an app's page, the title, status line, address and tabs line up with the content below.

### Fixed
- An app whose first deploy failed shows its language icon.

## [0.8.0] - 2026-12-25

### Added
- **Dashboard** is the first menu entry and the page you land on after login. Admins see user, app and database totals, app status, inbound and outbound traffic, load, RAM and disk trends, and failed logins in the last 15 minutes. Other users see their own apps and quota.
- **MCP keys** can be created, listed and revoked in the panel under **Account → Key MCP**. Creating one requires your password, plus an Authenticator code if two-factor login is on.

### Changed
- New look in light and dark mode. The interface uses Inter; logs and technical values use IBM Plex Mono. Both fonts are served by the panel.
- Phone layout: tables become cards that load more as you scroll, the bottom tab bar gives every label room, and **Lainnya** opens a grid of the remaining pages.
- **Server → Jaringan** is grouped into panel address, app port access and advanced network access.
- Pages show a placeholder while they load.

## [0.7.0] - 2026-12-25

### Added
- **Server → Database** can set up PostgreSQL 18, MariaDB 11.4, and MySQL 8.4 in Docker. Each engine runs in a shared container with a persistent volume and a private bridge address. Admins control which engines users can create databases on.
- Database creation and deploy support the enabled engines. All engines share the user's database quota. Runova provisions per-database credentials for Docker engines and injects connection variables when the app deploys. DBX and panel backups still cover host PostgreSQL.

### Changed
- Deploy starts with a compact file picker or a Docker image, then opens configuration and the deploy summary.
- Project and Canvas screens were removed. Existing apps, databases, and project records are preserved. Old project links redirect to Apps or Deploy.

## [0.6.0] - 2026-12-25

### Added
- **Server → Migrasi** lists registered PostgreSQL databases with search by database name or owner and pagination. Copy one row or queue up to 25 selected databases to Docker. Copies run sequentially and leave production connections on the source.
- **Server → Database** lets admins allow or block creation of new managed host PostgreSQL databases. Existing databases remain accessible. PostgreSQL Docker is available as a copy target.

### Changed
- Server settings are organized into tabs for overview, runtime catalog, database, migration, networking, quotas and integrations. The runtime catalog shows the Java logo, version and image.
- Projects are grouped under **Aplikasi**. The deploy page has a project selector, source choices and a step indicator.

## [0.5.0] - 2026-12-25

### Added
- Named projects have their own Canvas with configured app-to-database links. Open it from Projects or an app's details. Deploy within a project through Source, Configuration, and Review.
- Authenticator-based two-factor authentication is available from the account menu. Enroll with a QR code and use a six-digit code when signing in. Server operators can recover access with `runova admin reset-2fa USERNAME`.
- **Server → Migrasi ke Docker** stages a selected PostgreSQL database in a separate PostgreSQL 18 container and volume. It takes a snapshot, verifies the copy and stops the new container. Production connections stay on the source. Any switch to the copy is a separate operation.

### Fixed
- Sidebar hover and active states use the same rounded shape and background.

## [0.4.0] - 2026-12-24

### Added
- Workspace Canvas shows your apps, PostgreSQL databases and their configured links. Open a service from its card, save its position in your browser or open your self-hosted DBX when enabled.
- Read-only MCP connections expose the owner's workspace through `/mcp`. Issue, list and revoke named keys with `runova mcp`. SQLite migration 0009 stores key digests and expiry times.
- The panel uses ivory and charcoal themes with a rounded sidebar selection. Terminal modules load on demand, and the app list reuses server information between refreshes.
- **Program arguments for JARs and binaries.** The **Parameter** section on the Deploy page and a field in Lanjutan → Runtime take arguments that are added after the program, such as `serve --listen :8080` or `--spring.profiles.active=prod`; quotes group words and no shell is involved. The JVM options (`-Xmx256m -Dname=value`) moved to the same section. API: `start_cmd` in `POST /api/apps` and `PATCH /api/apps/{id}` now works for every kind of app; it applies after a redeploy.
- **Settings for deploying Docker images.** New `image` runtime (off by default), `image_max_mb` (default 2048, 1–20000) and an image allowlist (`images_allowlist`, up to 20 patterns). The allowlist can only be changed on the server with `runova panel set --images 'ghcr.io/acme/*,ghcr.io/acme/app'` (`""` clears it); `PUT /api/settings` keeps the stored list.
- **Create, deploy and roll back Docker image apps.** An image app runs `repo@digest` with the same isolation as every other app (non-root user, memory limit, read-only root filesystem); no artifact is mounted. An optional start command (one line, `sh -c '...'` when a shell is needed) replaces the image's entrypoint, the image's working directory is kept, and empty variables stay unset so the image's own values apply. Image apps must use absolute folder paths and keep the folders the image marks as `VOLUME`. Each deploy, new version, redeploy and rollback checks the image runtime and allowlist again, and pulls the image by digest with the app's registry login when the server no longer has it. The health check waits up to 120 seconds.
- **Unused Docker images are removed.** After a deploy, an app's image is removed from the server once it is outside that app's last 3 deployments, unless another app, an app's current deployment or a waiting upload still uses it. Deleting or expiring an image upload, or deleting an app (or its user), removes the image the same way. A failed removal (for example, a container still uses the image) is only logged.
- **Plain-words diagnosis for failed image apps.** A failed image pull says the image could not be downloaded from the registry (not the Docker Hub runtime text). An image app that stops because its entrypoint switches user (`su-exec`, `gosu`) is told to fill in the start command, with the image's CMD; one that writes outside its saved folders is told which folder to save. Registry tokens never appear in it.
- **API for checking images and registry logins.** `POST /api/images/inspect` `{ref, credential_id?}` pulls the image by digest and returns a review like an upload (`GET /api/images/inspect/progress` shows the pull's progress); a user checks one image at a time (409 otherwise), and the check counts against the pending-upload limit (a new check replaces the user's earlier image upload). `GET/POST /api/registry-credentials` and `DELETE /api/registry-credentials/{id}` manage a user's registry logins: the token is stored sealed and is never returned, logged or written to Aktivitas (`registry.add`, `registry.delete` carry only host and username); deleting a login an app uses is refused with the app names. `PUT /api/registry-credentials/{id}` `{username, token}` replaces the login of one of your own credentials (Aktivitas `registry.update`, host and username only), so an expired token can be renewed while apps use it. `PATCH /api/apps/{id}` accepts `registry_credential_id` (`null` clears it; another user's credential is 404, one for another registry than the image's is 400); it applies at the next pull, no redeploy. `GET /api/server` adds `images_allowlist`, `image_max_mb` and `images_bytes`. The terminal now opens for image apps and says "Image ini tidak punya shell" when the image has no `/bin/sh`.
- **Deploy Docker images from the panel.** Deploy → **Image** (shown once an admin turns the Image runtime on): type a reference, pick a registry login for a private image, and Periksa image pulls it with a progress bar and shows the port, user, entrypoint, cmd and working directory, a warning when the image expects root, an optional Perintah start, and the folders the image marks as VOLUME (ticked and locked). An image app's Lanjutan tab edits the start command and switches or clears its registry login; Umum offers a new tag as a new version. **Akun → Registry** (account menu) adds, rotates (Ganti token) and deletes logins; a token is only ever in the field while you type it. **Server** shows the allowlist read-only with the `sudo runova panel set --images` command, edits the image size limit and shows the total size of the images apps use. Image apps get the Docker logo, and the fake backends (`RUNOVA_FAKE_BACKENDS=1`) know two sample images.
- **Docs, examples and a local-registry end-to-end test for image deploys.** `docs/examples/Dockerfile.runova` (multi-stage, `USER 10001`, data in `/data`, reads `PORT`) and `docs/examples/github-actions-image.yml` (build and push to `ghcr.io/${{ github.repository }}` on every push to `main`); `test/e2e/stack.sh` now also starts two local registries (one with a login) and `test/e2e/image.sh` deploys, redeploys, versions and rolls back image apps against them.
- **Open your databases in DBX.** An admin turns it on under **Server → DBX** (off by default; the pinned [DBX](https://github.com/t8y2/dbx) 0.6.84 image, about 430 MB, is downloaded then, with progress). **Database → Buka di DBX** starts a DBX of your own in a new tab, already connected to all your databases with your own PostgreSQL account. Each DBX is a locked down container (non-root, read-only, 256 MB, its own internal network without internet, nothing on disk) that stops after 15 idle minutes or 8 hours; at most 3 run at once, outside the memory quotas. History and SQL saved in DBX are lost when it stops, and exports and imports work up to about 60 MB. On a server with a hosting domain DBX gets its own address below it (`dbx.<hosting domain>`, a single-use link and a separate cookie); without one it sits on the panel's address and the Server page warns about that. New: `POST /api/dbx`, `GET /api/dbx` (admin), settings `dbx_enabled` and `dbx_domain`, `dbx_enabled` in `GET /api/info`, Aktivitas `db.dbx`. The name `dbx` is now reserved on hosting domains (apps that already have it keep it), and a hosting domain DBX uses cannot be turned off or deleted. Plugins, AI, MCP, SSH, tunnels, cloud sync and scheduled backups in DBX are closed.
- **Notifications on Telegram.** An admin sets one bot for the server under **Server → Bot Telegram** (token from @BotFather, stored sealed and never returned). Each user connects their own account under the account menu → **Notifikasi Telegram** with a single-use link that works for 10 minutes; from then on everything that reaches their bell is also sent to their private chat, with a link to the app when the panel has a domain. Messages wait up to 24 hours while Telegram is unreachable, and blocking the bot disconnects the account with a note in the bell. Runova only calls out to Telegram, so no public address or webhook is needed; the bot takes no commands. New: `GET /api/telegram`, `POST`/`DELETE /api/telegram/link`, `PUT`/`DELETE /api/telegram/bot` (admin), Aktivitas `telegram.bot`, `telegram.link`, `telegram.unlink`. Database migration `0008`.

## [0.3.15] - 2026-11-18

### Added
- **Admins can open another user's apps from Pengguna.** Each row links to a new user page (`#/users/<id>`): profile, quota and usage (apps, memory, disk, databases), the user's apps with status, active version, domain, memory and last deploy, and their databases with size. An app opens on its usual page (Umum, Deployment with the timeline, live Log, Monitoring, File, Domain, Lanjutan) under a banner "Milik <user> — kamu melihat sebagai admin". `GET /api/users/{id}`; `GET /api/apps?all=1` now names each app's owner, and **Aplikasi → Semua pengguna** shows it on the card (also on phones and when the admin has no apps).
- Every admin action on someone else's app is in Aktivitas with the target `owner/app` (`target:budi/billing`): restart, stop, start, domain changes, opening the live log (`log.view`, at most once per 10 minutes) and file downloads (`file.download`). The owner gets a notification when an admin restarts, stops or starts the app or changes its domains.

### Changed
- **What an admin may do in another user's app is now enforced by the server.** Admins see everything and run the app (restart, stop, start, domains). Deploying a new version, redeploying, rolling back, changing settings or environment, revealing secret values, changing files, the terminal and deleting the app answer 403 "Hanya pemilik aplikasi yang bisa melakukan ini"; before, the API allowed most of these to admins. Secret values are never shown to an admin. Other users still get 404 for every endpoint, WebSockets included. The matrix and the reasons are in `docs/superpowers/notes/admin-view.md`.

### Fixed
- Opening an app that does not exist (or another user's, for a normal user) shows "Aplikasi tidak ditemukan" with a way back instead of an empty page.

## [0.3.14] - 2026-11-06

### Fixed
- **A browser tab opened before an update no longer shows the old panel against the new server.** After `sudo runova update`, a tab that was still open kept running the previous panel's code, so it could show things the server had removed (for example "Kuota CPU habis (NaN core)" after CPU became shared). Every response now names the panel build (`X-Runova-Panel`, also in a `<meta>` of the page); when a tab sees another build it shows "Runova di server sudah diperbarui" with a **Muat ulang** button, to every user.

## [0.3.13] - 2026-11-06

### Added
- **Applications come back after a server reboot.** When Runova starts it starts again every app that ought to run (status running or starting) whose container Docker left stopped. Most servers (Spring Boot, Go with signal handling) exit 0 on Docker's shutdown SIGTERM, which the `on-failure` restart policy never restarts, so before this they stayed down until someone pressed Jalankan. Apps go through the same wait as Jalankan (status starting, then running when the port opens, JAR time limits, OOM and restart detection), one every 5 seconds so many JVMs do not fight for the CPU. Apps stopped by a user or marked failed are left alone. Each revived app raises one notification ("Aplikasi … dinyalakan lagi setelah server dimulai ulang") and one Activity entry, once per start of Runova.
- The installer enables `docker` and `containerd` at boot explicitly (idempotent), instead of relying on the apt package.
- `docs/operations.md`: what comes back by itself after a reboot. `test/system/run.sh` reboots the whole systemd server and checks that the panel and the app answer again.

### Changed
- **CPU is shared.** Every app may use all of the server's cores; there is no CPU quota per user and no CPU size per app any more. When the CPU is busy, all apps get an equal share (Docker's default weight). Only memory and disk are shared out. The CPU field is gone from the user quota form, the "Kuota kamu" sidebar, the Users table, the deploy wizard, the Resource card in Lanjutan and the app cards. Database migration `0006` drops the CPU columns; nothing else changes.
- Apps created before this update lose their CPU cap when Runova starts, without a redeploy or restart.
- **Clearer Server page.** Each tile has one meaning: **CPU server** (load average against the number of cores), **Memori server** (in use of the total), **Disk server** (in use of the total), and, under them, **Memori aplikasi** and **Disk aplikasi** (how much is shared out to apps; for disk also how much they filled). Disk aplikasi warns when apps may still write more than the server has free. "Dibagikan" is the one word for what apps were given, everywhere.
- Measured sizes next to MB and GB figures read "< 1 MB" instead of a bare byte count, and GB shows one decimal.
- The CPU chart of an app is relative to all of the server's cores.
- A JAR waits 3 minutes for its port (it used to depend on its CPU size), still extended up to 6 minutes while its log keeps moving; a restart loop or OOM still fails at once.

## [0.3.12] - 2026-11-06

### Fixed
- **A JAR app that is OOM-killed while it starts no longer hides behind "Menunggu aplikasi siap".** Docker's restart policy started the killed container again before the next check, so the deploy waited out its full timeout while the app looped. The health wait now notices a restart (restart count, start time, the "restarting" state, Docker's `die`/`oom` events) and fails at once: the "Menunggu aplikasi siap" step and the problem card read "Memori habis (OOMKilled)" with what to do, or "Aplikasi berhenti dan dinyalakan ulang (exit code N)". The new container is removed and the old version keeps serving, as with any failed deploy.
- Restart and Jalankan stop an app that keeps being restarted this way and mark it failed with the same diagnosis; before, it looped in the background.
- The memory hint for Java names what helps: more memory (Spring Boot with JPA needs more than 192 MB to start), or `-XX:TieredStopAtLevel=1` when memory must stay small. A `java.lang.OutOfMemoryError` in the log is reported as such.

### Changed
- **New log viewer** in the Log tab and on a deployment's page. It stays smooth with tens of thousands of lines (only visible rows are drawn, new lines land once per frame, the last 20,000 lines are kept). It follows the end while you are there; scroll up and it stays put with an "N baris baru" button to return. One aligned time column that can be hidden (the app's own timestamp moves to the tooltip, so no line shows two). Level badges and a level filter, search with highlights, Enter/Shift+Enter and "Hanya cocok", folded stack traces, ANSI colors, banners kept as written, line selection to copy, download, clear and font size. A **"Container dimulai ulang"** marker shows each time the container started again. The Jeda button is gone: scrolling up pauses.
- The log WebSocket first sends `{"type":"start","started_at":…}`; the panel reconnects after the container restarts and continues without repeating lines.

## [0.3.11] - 2026-11-05

### Changed
- README is short and written for people installing Runova: what you get, new screenshots (file manager, database tables and query, deploy timeline, activity), a six-step install, update and rollback.
- Technical material moved out of the README into its own documents, in English and Indonesian: `docs/architecture.md`, `docs/domains.md`, `docs/operations.md` and `docs/development.md`. The installation guide links to them.

## [0.3.10] - 2026-11-05

### Added
- **File manager in the File tab.** Clickable breadcrumb with the folder kept in the URL (`#/apps/<id>/files?path=storage/2026`), up button, filter, list and grid view (image thumbnails), sortable Name/Size/Modified with folders on top, folder item counts.
- Select several items (checkbox, Shift-click, Ctrl+A) to download them as one ZIP or delete them together; keyboard: arrows, Enter opens, Backspace goes up, Delete deletes (with confirmation), F2 renames.
- Row menu (⋯ and right-click): preview, download (folders as ZIP), rename, move to another folder, copy the app's path (`./storage/x.png`, `/data/storage/x.png`, `/app/storage/x.png`), delete. Saved folders show why they cannot be renamed, moved or deleted.
- Upload several files at once or drag them onto the list, with progress per file; new folder.
- Preview panel: PNG/JPEG/GIF/WebP images and text files up to 1 MB (line numbers), with size, detected type, time and paths. SVG, PDF and other files are download only.
- Footer with item count, folder size and the app's disk bar (warning at 80 %, full at 100 %). Phones get compact rows and an action sheet.
- API: `POST /api/apps/{id}/files/folder`, `POST …/files/move`, `GET …/files/zip`, `GET …/files/info`, `GET …/files/preview`; multi-file upload. Activity: `file.rename`, `file.mkdir`.
- **Tabel and Query on the Database page.** After choosing a database: its tables (rows, size, columns with type, null, default and primary key), a table's rows 100 per page, Kosongkan (truncate) and Hapus tabel (drop) with the table name typed to confirm.
- Query editor with line numbers and Ctrl+Enter: Baca mode (SELECT, WITH, EXPLAIN, SHOW in a read-only transaction, 10 s) or Tulis mode (also INSERT, UPDATE, DELETE, TRUNCATE, CREATE/ALTER/DROP TABLE or INDEX, 30 s). One statement per run, results up to 1,000 rows / 5 MB, rows affected for DML, PostgreSQL errors with the line. History of the last 50 queries per database in the browser; result as CSV.
- Restore a database from an uploaded `pg_dump -Fc` file (up to the upload limit, database name typed to confirm) and **Export** a fresh dump as a download.
- API: `GET /api/databases/{id}/tables`, `GET …/tables/{table}/data`, `POST …/tables/{table}/truncate`, `DELETE …/tables/{table}`, `POST …/query`, `POST …/restore-upload`, `GET …/export`. Activity: `db.query`, `db.table_truncate`, `db.table_drop`, `db.restore_upload`, `db.export`.

### Changed
- `DELETE /api/apps/{id}/files` takes `{"paths": [...]}`; one refused path removes nothing.
- The panel's own PostgreSQL work in a user's database (tables, queries, restores, exports) logs in as that user's role over `127.0.0.1`, never through Runova's role; restoring a stored backup does too. Runova's `pg_hba.d/runova.conf` now always allows `127.0.0.1/32` with `scram-sha-256`.
- Lanjutan cards share one layout: title and description on the left, save action at the right of the card footer.

### Fixed
- Folder tersimpan: "Tambah folder" and "Simpan folder" no longer stack against each other. The card has a clear empty state, rows show where each folder came from (detected or added), "Tambah folder" sits in the header (under the list on the review page) and "Simpan folder" in the footer, enabled only after a change and marked "Belum disimpan".

## [0.3.9] - 2026-11-05

### Added
- `CHANGELOG.md` and `CHANGELOG.id.md` covering every release.

### Changed
- GitHub release notes are taken from the version's changelog section (`scripts/changelog.sh`); a tag without a section fails before anything is built.

### Fixed
- README no longer calls 0.3.4 unreleased.

## [0.3.8] - 2026-11-05

Schema 4 → 5.

### Added
- **App workspace.** Each app has a workspace shown in the panel as `<app>/` (server: `/var/lib/runova/data/<user>/<app>`; container: `/data`, the working directory). Relative paths such as `./storage` land there and survive redeploys and restarts.
- **Saved folders, detected automatically** from `.env.example`, `application.properties` and `application.yml` (`STORAGE_PATH=./storage`, `app.upload-dir`, `spring.servlet.multipart.location`, `${user.dir}/uploads`, …), listed on the review page and editable in Lanjutan → Folder tersimpan. Absolute paths such as `/app/storage` are mounted from the workspace, so apps writing there no longer fail with "read-only file system". System paths, `/tmp` and `..` are refused; links are never followed.
- **Disk quota per app.** Users get a Disk quota (default 1024 MB) split across their apps; each app picks a size at deploy (presets 256/512/1024 MB). Workspaces are measured every 5 minutes and around deploys and uploads: warning at 80 %, "Disk penuh" and new deploys refused at 100 %. Running apps are never stopped (soft limit; a hard limit needs XFS project quota).
- **File tab**: browse, download, delete and upload files in the workspace (owner and admins only; downloads are always attachments).
- Disk usage on Umum, app cards, Pengguna and Server.

### Changed
- `PATCH /api/users/{id}` merges `quota` into the stored quota; fields left out keep their value.

### Upgrade
- Existing apps keep running with disk "belum dibatasi" until the owner picks a size in Lanjutan. Apps that write to an absolute path: add it under Lanjutan → Folder tersimpan and redeploy.

## [0.3.7] - 2026-11-05

### Fixed
- **Redeploying a Spring Boot app failed at "Menunggu aplikasi siap".** The 60 s wait was shorter than a Spring Boot start on 0.5 core (57 s alone, 69 s during a zero-downtime redeploy). JAR apps now wait 90 s per core (at least 3 min, at most 15 min), longer while the JVM is still logging its start-up.
- Restart and Start wait until the app's port is open: "Memulai…", then "Berjalan" or "Gagal" with the reason.
- A failed health check names how long the JVM ran, its last log line, and the port Tomcat started on.

### Changed
- Port labels: "Port aplikasi (di dalam container)", "Akses IP", and the internal host port only in the technical details. An empty Port on the Deploy page shows and stores the port that will be used.

## [0.3.6] - 2026-11-05

### Fixed
- Collapsing the sidebar left the page blank. The content now fills the window and the sidebar slides smoothly (no animation with reduced motion).

## [0.3.5] - 2026-11-05

### Fixed
- Typing in an environment variable field on the Deploy page lost focus after every character.

## [0.3.4] - 2026-11-05

Schema 2 → 4.

### Added
- **Deployment timeline.** Every deployment records its steps (upload checked → runtime image → network/data/port → create → start → wait until ready → switch traffic → stop old version) with timing, shown live.
- Plain-language failure diagnosis with a suggestion and technical detail (port not opened in time, OOMKilled, Java version, Caddy refusing the address, crash loop with last exit code).
- Container logs kept per deployment, so failed and stopped apps still have logs; full-width log viewer with wrap, search, level filter, folded stack traces, copy, download and jump to the first error.
- **Database variables filled automatically.** Choosing a database fills detected variables such as `DB_URL`, `DB_HOST`, `DB_USER`, `DB_PASSWORD`, `JDBC_URL`, `SPRING_DATASOURCE_*` (URL format matches the app), password included and never sent to the browser; each can be overridden. SSH tunnel instructions on the Database page.
- **Activity explorer**: search syntax (`aksi:` `pelaku:` `target:` `ip:` `hasil:`, phrases, exclusions), time range, histogram with zoom, facets, expandable rows, paging, live refresh.
- **Users list**: search, role filter with counts, sortable columns, paging, usage bars.

### Changed
- **Deploy page**: upload, then one review page with the app name on top, detected runtime/Java/port, address, database, required variables first, size presets, advanced options folded; afterwards the page follows the deployment live.
- A failed deploy keeps a running app "Berjalan" with a warning instead of "Gagal".
- IP access links use the LAN address when the public IP belongs to a proxy; DNS check offers "Pakai IP ini" behind NAT.
- `GET /api/users` is paged (`{items, total, …}`); `GET /api/usage` was removed.

### Fixed
- JAR apps get `SERVER_PORT` as well as `PORT`, so Spring Boot listens where Runova checks.
- Behind nginx, new hosting subdomains failed with `tls: internal error` / 502. With a trusted proxy set, Caddy issues every certificate from its internal CA; nginx may redirect port 80 itself. Domain status names the cause.
- Status badges, error cards, Server page cards.
- The binary env scan no longer reports TLS key-log labels (`CLIENT_HANDSHAKE_TRAFFIC_SECRET`) as variables.

### Upgrade
- Behind nginx: make sure Proxy di depan Runova holds the nginx IP (`sudo runova panel set --trusted-proxy <IP>`). nginx needs no change.

## [0.3.3] - 2026-11-04

### Added
- **Trusted proxies** (`sudo runova panel set --trusted-proxy <IP>`, Server card, installer `--trusted-proxy`): behind nginx, the login limit and activity log use each visitor's real IP; forged `X-Forwarded-For` is ignored.
- Guide [nginx in front of Runova](docs/nginx-front-proxy.md) with a tested example config, wildcard certificates through certbot and Cloudflare DNS, and troubleshooting for `ERR_TOO_MANY_REDIRECTS`.

## [0.3.2] - 2026-11-04

### Changed
- macOS-style app icon (rocket on a dark squircle) for the panel logo, favicon, touch icon and README.

## [0.3.1] - 2026-11-04

### Changed
- Terminal output of the installer, `get.sh` and the `runova` binary in English, with per-step progress and a log file (`/var/log/runova-install.log`).
- README and install guide in English by default; Indonesian in `*.id.md`.

### Fixed
- Interactive install with `curl … | sudo bash` stopped silently on Ubuntu 26.04 (sudo-rs). `get.sh` now asks on the terminal itself.

## [0.3.0] - 2026-11-04

### Added
- Admin-only banner when a newer release exists (checked by the server every 6 hours; can be turned off on Server).
- `sudo runova update [--check] [--version X.Y.Z] [--yes]` and `sudo runova rollback` (previous binary and database backup).

## [0.2.0] - 2026-11-03

Schema 1 → 2.

### Added
- **Hosting domains**: the admin registers a wildcard domain; users pick `<label>.<domain>` for their apps without touching DNS. DNS check, per-subdomain certificates, subdomain quota equal to the app quota.

## [0.1.0] - 2026-11-03

First release.

### Added
- One-command installer for Ubuntu Server 26.04 (Docker, Caddy, PostgreSQL 18, systemd, ufw), panel by domain (HTTPS) or IP:port.
- Upload `.jar` (Java 8–25), static or glibc Linux binaries, or `.tar.gz` with `.env.example`; runtime, port and environment detection; language logos.
- One hardened Docker container per app (read-only root, no capabilities, own network per user), zero-downtime or stop-start deploys, rollback, crash-loop detection, logs, web terminal, monitoring.
- Domains with automatic HTTPS through Caddy, IP access per app.
- PostgreSQL role per user, databases with daily backups, restore and download.
- Users with quotas (apps, memory, CPU, databases), login limit, activity log, notifications.
- Versioned database migrations with automatic backups.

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
