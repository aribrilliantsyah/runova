import * as api from "/assets/js/api.js";
import { h, icon, fmtMB, fmtNum, fmtSize, fmtTime, pct, bar, clear, poll, fill } from "/assets/js/dom.js";
import { act } from "/assets/js/components/act.js";
import { dialog } from "/assets/js/components/dialog.js";
import { hostingCard } from "/assets/js/components/hostingcard.js";
import { postgresCopy } from "/assets/js/components/pgcopy.js";
import { telegramCard } from "/assets/js/pages/telegram.js";
import { quotaForm } from "/assets/js/components/quotaform.js";
import { databaseLogo, kindLogo, pgLogo, RUNTIMES } from "/assets/js/kinds.js";
import { toast } from "/assets/js/toast.js";

const POLL_MS = 15000;
const SECTIONS = [
  ["", "Ringkasan"], ["runtime", "Katalog runtime"], ["database", "Database"],
  ["migration", "Migrasi"], ["network", "Jaringan"], ["limits", "Kuota"], ["integrations", "Integrasi"],
];

/** stat(...) → one tile; note, when given, is a warning under the bar. */
function stat(ic, label, value, of, percent, { note, title, id } = {}) {
  return h(
    "div",
    { class: note ? "stat warn" : "stat", title: title || null, "data-stat": id || null },
    h("div", { class: "l" }, icon(ic), label),
    h("div", { class: "v" }, value, h("small", {}, of)),
    percent == null ? null : bar(percent),
    note ? h("div", { class: "note" }, icon("triangle-alert"), h("span", {}, note)) : null,
  );
}

function service(ic, name, ok, detail, errText) {
  const text = ok ? detail : errText || "Tidak aktif";
  return h(
    "section",
    { class: "card" },
    h(
      "div",
      { class: "bd svc" },
      h("div", { class: "hd" }, h("span", { class: "ic" }, icon(ic)), h("b", {}, name), h("span", { class: `chip ${ok ? "ok" : "err"}` }, ok ? "Aktif" : "Mati")),
      h("div", { class: "det muted mono", title: text }, text),
    ),
  );
}

export function renderServer(root, { section = "" } = {}) {
  if (!SECTIONS.some(([key]) => key === section)) section = "";
  let st = null;
  let upd = null;
  let dbx = null;
  let engineState = { engines: [], setup: {} };
  let settings;
  const hosting = hostingCard();
  const pgCopy = postgresCopy();
  const telegram = telegramCard();
  const view = h("div", { class: "pb srv" });
  const sub = h("p", {});
  const nav = h("nav", { class: "section-nav", "aria-label": "Setelan server" }, SECTIONS.map(([key, label]) =>
    h("a", { href: "#/server" + (key ? "/" + key : ""), "aria-current": key === section ? "page" : null }, label)));
  root.append(h("section", {}, h("div", { class: "ph" }, h("div", {}, h("h1", {}, "Server"), sub)), nav, view));
  requestAnimationFrame(() => {
    const selected = nav.querySelector('[aria-current="page"]');
    if (!selected || !nav.isConnected) return;
    nav.scrollLeft = Math.max(0, selected.getBoundingClientRect().right - nav.getBoundingClientRect().right + 5);
  });

  const MB = 1048576;
  const size = (mb) => fmtSize(mb * MB);

  // CPU is shared by every app, so the server shows the host's load, not an allocation.
  function cpuStat(host) {
    const load = host.load_avg;
    if (!load) return stat("cpu", "CPU server", `${host.cpus} core`, "dipakai bersama semua aplikasi", null, { id: "cpu" });
    const [m1, m5, m15] = load.map((v) => fmtNum(Math.round(v * 100) / 100));
    return stat("cpu", "CPU server", m1, `beban dari ${host.cpus} core`, pct(load[0], host.cpus), {
      id: "cpu",
      title: `Beban rata-rata: ${m1} (1 menit), ${m5} (5 menit), ${m15} (15 menit). Angka ini rata-rata jumlah proses yang memakai atau menunggu CPU; di bawah ${host.cpus} berarti masih ada core yang longgar. Semua aplikasi memakai CPU bersama dengan bobot yang sama.`,
    });
  }

  function memStats(host, apps) {
    const shared = host.mem_alloc_mb;
    return [
      stat("memory-stick", "Memori server", size(host.mem_used_mb || 0), `terpakai dari ${size(host.mem_total_mb)}`, pct(host.mem_used_mb || 0, host.mem_total_mb), { id: "mem-server" }),
      stat("memory-stick", "Memori aplikasi", fmtMB(shared), `dibagikan ke ${apps.total} aplikasi, dari ${size(host.mem_total_mb)}`, pct(shared, host.mem_total_mb), {
        id: "mem-apps",
        note: shared > host.mem_total_mb ? `Lebih dari memori server. Bila semua aplikasi memakai jatahnya penuh, server kehabisan memori.` : null,
      }),
    ];
  }

  function diskStats(host, apps) {
    const shared = host.app_disk_alloc_mb || 0;
    const filled = host.app_disk_used_bytes || 0;
    const sized = host.app_disk_apps ?? apps.total;
    const free = Math.max(host.disk_total_mb - host.disk_used_mb, 0);
    // What apps may still write, against what the server has left: their filled part is already in disk_used_mb.
    const room = Math.max(shared - filled / MB, 0);
    return [
      stat("hard-drive", "Disk server", size(host.disk_used_mb), `terpakai dari ${size(host.disk_total_mb)}`, pct(host.disk_used_mb, host.disk_total_mb), { id: "disk-server" }),
      stat("hard-drive", "Disk aplikasi", fmtMB(shared), `dibagikan ke ${sized} aplikasi, ${fmtSize(filled)} terisi`, pct(filled, shared * MB), {
        id: "disk-apps",
        title: sized < apps.total ? `${apps.total - sized} aplikasi lama belum punya ukuran disk: isinya diukur dan ikut "terisi", tetapi belum dibatasi.` : null,
        note: room > free ? `Sisa disk server ${size(free)}, lebih kecil dari ${size(room)} yang masih boleh diisi aplikasi. Disk server bisa penuh sebelum aplikasi mencapai batasnya.` : null,
      }),
    ];
  }

  function paintStatus() {
    const { host, apps, docker, caddy, postgres } = st;
    sub.textContent = `${host.hostname} · ${host.os} · ${host.arch}`;
    const [memServer, memApps] = memStats(host, apps);
    const [diskServer, diskApps] = diskStats(host, apps);
    return [
      // Server capacity on the first row; what apps were given, under the matching server figure.
      h(
        "div",
        { class: "stats srvstats" },
        cpuStat(host),
        memServer,
        diskServer,
        stat("package", "Aplikasi", String(apps.total), `${apps.running} berjalan, ${apps.stopped + apps.failed} berhenti`, pct(apps.running, apps.total), { id: "apps" }),
        memApps,
        diskApps,
      ),
      h(
        "div",
        { class: "g3" },
        service("container", "Docker", docker.ok, docker.version, docker.error),
        service("lock", "Caddy", caddy.ok, `${caddy.domains} domain`, caddy.error),
        service("database", "PostgreSQL", postgres.ok, `${postgres.version} · ${postgres.databases} database`, postgres.error),
      ),
    ];
  }

  function versionCard() {
    const sw = h("button", { class: "sw", type: "button", role: "switch", "aria-checked": String(settings.update_check !== false), "aria-label": "Periksa pembaruan" });
    sw.addEventListener("click", () => {
      const on = sw.getAttribute("aria-checked") !== "true";
      act(sw, async () => {
        await save(null, { update_check: on }, on ? "Pemeriksaan pembaruan dinyalakan" : "Pemeriksaan pembaruan dimatikan");
        dispatchEvent(new Event("runova:update"));
        await loadUpdate();
        paint();
      });
    });
    const latest = !upd?.enabled ? "Pemeriksaan dimatikan" : upd.latest ? `v${upd.latest}${upd.update_available ? " (ada pembaruan)" : ""}` : "Belum diperiksa";
    const checked = upd?.checked_at ? fmtTime(upd.checked_at) : "-";
    return h(
      "section",
      { class: "card", id: "versioncard" },
      h("header", {}, h("div", {}, h("h3", {}, "Versi Runova"), h("p", {}, "Memeriksa rilis baru tiap 6 jam dan menampilkannya sebagai banner untuk admin."))),
      h(
        "div",
        { class: "bd" },
        h(
          "dl",
          { class: "kv ver" },
          h("dt", {}, "Terpasang"),
          h("dd", { class: "mono", id: "ver-current" }, upd ? `v${upd.current}` : "-"),
          h("dt", {}, "Terbaru"),
          h("dd", { class: "mono", id: "ver-latest" }, latest),
          h("dt", {}, "Terakhir diperiksa"),
          h("dd", { id: "ver-checked" }, checked),
        ),
        h("div", { class: "setting" }, h("div", {}, h("b", {}, "Periksa pembaruan"), h("div", { class: "d" }, "Server menghubungi github.com; matikan bila server tanpa internet.")), h("div", { class: "ctl" }, sw)),
      ),
    );
  }

  async function loadUpdate() {
    try {
      upd = await api.get("/api/update");
    } catch {
      upd = null;
    }
  }

  // The public IP is what DNS points at; app IP ports are linked at the LAN address when
  // the public IP belongs to a proxy or NAT in front of this server.
  function ipHint() {
    const acc = st?.host?.ip_access;
    const base = "Dipakai Cek DNS, panduan domain, dan detail koneksi database. Kosong: panduan hanya menawarkan Cloudflare Tunnel.";
    const lan = st?.host?.local_ip;
    if (!lan || lan === settings.public_ip) return base;
    return [
      base,
      h(
        "span",
        { class: "iplocal" },
        icon("network"),
        h("span", {}, "IP lokal terdeteksi ", h("b", { class: "mono" }, lan),
          acc?.local ? ". Tautan akses IP aplikasi memakai alamat lokal karena port aplikasi tidak melewati proxy." : "."),
      ),
    ];
  }

  function field(label, input, hint) {
    const id = (input.id ||= "server-" + label.toLowerCase().replace(/[^a-z0-9]+/g, "-"));
    if (hint) input.setAttribute("aria-describedby", id + "-hint");
    return h("div", { class: "fld" }, h("label", { for: id }, label), input, hint ? h("div", { class: "hint", id: id + "-hint" }, hint) : null);
  }

  function settingsCards() {
    const q = quotaForm(settings.default_quota, { idPrefix: "dq" });
    const saveQuota = h("button", { class: "btn dark", type: "button" }, "Simpan bawaan");
    saveQuota.addEventListener("click", () => save(saveQuota, { default_quota: q.value() }, "Bawaan pengguna baru disimpan"));

    const runtimes = h(
      "div",
      { class: "rt", id: "rtlist" },
      RUNTIMES.map((r) => {
        // Image Docker is off until the admin turns it on; the others are on unless switched off.
        const sw = h("button", { class: "sw", type: "button", role: "switch", "aria-checked": String(r.offByDefault ? settings.runtimes[r.id] === true : settings.runtimes[r.id] !== false), "aria-label": r.label });
        sw.addEventListener("click", () => {
          const on = sw.getAttribute("aria-checked") !== "true";
          act(sw, () => save(null, { runtimes: { ...settings.runtimes, [r.id]: on } }, `${r.label} ${on ? "diizinkan" : "dimatikan"}`));
        });
        return h("div", { class: "rtitem" }, h("span", { class: "rtlogo" }, kindLogo(r.kind)), h("div", {}, h("b", {}, r.label), h("small", {}, r.image)), sw);
      }),
    );

    const upload = h("input", { class: "f", type: "number", min: "1", "aria-label": "Batas unggahan (MB)", value: String(settings.upload_limit_mb) });
    const pending = h("input", { class: "f", type: "number", min: "1", max: "50", "aria-label": "Unggahan tertunda per pengguna", value: String(settings.max_pending_uploads) });
    const saveUpload = h("button", { class: "btn dark", type: "button", onclick: () => save(saveUpload, {
      upload_limit_mb: Number(upload.value), max_pending_uploads: Number(pending.value),
    }, "Batas unggahan disimpan") }, "Simpan batas unggahan");
    const portMin = h("input", { class: "f", type: "number", "aria-label": "Port awal", value: String(settings.port_min) });
    const portMax = h("input", { class: "f", type: "number", "aria-label": "Port akhir", value: String(settings.port_max) });
    const publicIP = h("input", { class: "f mono", "aria-label": "IP publik server", placeholder: "203.0.113.15", value: settings.public_ip, spellcheck: "false" });
    const panelDomain = h("input", { class: "f mono", "aria-label": "Domain panel", placeholder: "panel.perusahaan.co.id", value: settings.panel_domain, spellcheck: "false" });
    const panelPort = h("input", { class: "f", type: "number", "aria-label": "Port panel", placeholder: "kosong = tidak dipakai", value: settings.panel_port || "" });
    const nets = h("textarea", { class: "f", "aria-label": "Jaringan PostgreSQL yang diizinkan", placeholder: "203.0.113.0/24", spellcheck: "false", style: { "min-height": "72px" } });
    nets.value = settings.pg_allowed_nets.join("\n");
    const proxies = h("textarea", { class: "f", "aria-label": "Proxy di depan Runova", placeholder: "10.0.0.5", spellcheck: "false", style: { "min-height": "56px" } });
    proxies.value = settings.trusted_proxies.join("\n");
    const saveServer = h("button", { class: "btn dark", type: "button" }, "Simpan setelan");
    saveServer.addEventListener("click", () =>
      save(saveServer, {
        port_min: Number(portMin.value),
        port_max: Number(portMax.value),
        public_ip: publicIP.value.trim(),
        panel_domain: panelDomain.value.trim().toLowerCase(),
        panel_port: Number(panelPort.value) || 0,
        pg_allowed_nets: nets.value.split(/[\s,]+/).filter(Boolean),
        trusted_proxies: proxies.value.split(/[\s,]+/).filter(Boolean),
      }, "Setelan disimpan"),
    );

    q.node.classList.add("two");
    const card = (title, desc, body, foot, attrs) =>
      h("section", { class: "card", ...attrs }, h("header", {}, h("div", {}, h("h3", {}, title), desc ? h("p", {}, desc) : null)), h("div", { class: "bd" }, body), foot ? h("footer", {}, foot) : null);
    const group = (title, ...fields) => h("fieldset", { class: "network-group" }, h("legend", {}, title), ...fields);

    return {
      limits: [
        card("Bawaan untuk pengguna baru", "Bisa diubah per pengguna lewat tombol Kuota.", q.node, saveQuota),
        card("Unggahan", "", h("div", { class: "two" }, field("Batas ukuran unggahan (MB)", upload), field("Unggahan tertunda per pengguna", pending)), saveUpload),
      ],
      network: [h("div", { class: "network-layout" },
        card(
          "Jaringan dan alamat server",
          "Atur akses ke panel, aplikasi, dan PostgreSQL host.",
          h(
            "div",
            { class: "network-form" },
            group("Alamat panel",
              field("IP publik server", publicIP, ipHint()),
              h("div", { class: "two" },
                field("Domain panel", panelDomain, "Gunakan domain untuk HTTPS otomatis lewat Caddy."),
                field("Port panel", panelPort, "Opsional untuk akses lewat IP:port. Pilih domain atau port."))),
            group("Akses aplikasi lewat IP",
              h("p", { class: "hint" }, "Runova mengambil port aplikasi dari rentang ini."),
              h("div", { class: "two" }, field("Port awal", portMin), field("Port akhir", portMax))),
            group("Akses jaringan lanjutan",
              field("Jaringan PostgreSQL yang diizinkan", nets, "Satu CIDR per baris, misalnya 203.0.113.0/24. Subnet Docker otomatis diizinkan."),
              field("Proxy di depan Runova", proxies, "Isi satu IP atau CIDR proxy per baris agar Runova memakai IP asli pengunjung. Proxy menangani sertifikat publik dan Caddy memakai CA internal. Kosongkan untuk akses langsung.")),
          ),
          saveServer,
        ),
        hosting.node,
      )],
      runtime: [card("Katalog runtime", "Pilih runtime yang boleh dipakai untuk deploy baru.", runtimes, null, { class: "card rtcard" }), imageCard()],
    };
  }

  function databaseCatalog() {
    const enabled = !settings.postgresql_create_disabled;
    const toggle = h("button", { class: "sw", type: "button", role: "switch",
      "aria-checked": String(enabled), "aria-label": "Izinkan database PostgreSQL baru",
      onclick: () => save(toggle, { postgresql_create_disabled: enabled }, enabled ? "Pembuatan PostgreSQL dinonaktifkan" : "Pembuatan PostgreSQL diizinkan"),
    });
    const item = (mark, title, detail, action) => h("div", { class: "rtitem" },
      h("span", { class: "rtlogo" }, mark), h("div", {}, h("b", {}, title), h("small", {}, detail)), action);
    const engines = engineState.engines || [];
    const setup = engineState.setup;
    function setupEngine(engine) {
      return dialog({
        title: "Setup " + engine.name,
        body: h("p", {}, "Runova akan mengunduh " + engine.image + ", membuat volume persisten, dan menjalankan satu engine bersama di jaringan Docker."),
        submit: "Setup engine",
        onSubmit: async () => {
          engineState.setup = await api.post("/api/server/database-engines", { engine: engine.id });
          paint();
        },
      });
    }
    function action(engine) {
      if (!engine.ready) return h("button", { class: "btn sm", type: "button", disabled: setup.state === "running",
        onclick: () => setupEngine(engine) }, setup.state === "running" && setup.engine === engine.id ? "Menyiapkan…" : "Setup");
      const allowed = settings.docker_databases?.[engine.id] === true;
      const sw = h("button", { class: "sw", type: "button", role: "switch", "aria-label": "Izinkan database " + engine.name,
        disabled: setup.state === "running" && setup.engine === engine.id,
        "aria-checked": String(allowed), onclick: () => save(sw, { docker_databases: { ...settings.docker_databases, [engine.id]: !allowed } }, "Izin database disimpan") });
      return h("span", { class: "engine-action" }, sw);
    }
    return h("section", { class: "card rtcard" },
      h("header", {}, h("div", {}, h("h3", {}, "Katalog database"), h("p", {}, "Setup engine Docker, lalu nyalakan izin pembuatan database."))),
      h("div", { class: "bd" },
        setup.error ? h("p", { class: "err", role: "alert" }, setup.error) : null,
        h("div", { class: "rt engine-catalog" },
          engineState.pg_host_disabled ? null : item(pgLogo(), "PostgreSQL host", "Database terkelola", toggle),
          engines.map(engine => item(databaseLogo(engine.id), engine.name, engine.image.replace("docker.io/library/", ""), action(engine))),
        )));
  }

  // Fails while Docker is down, which this page has to show.
  async function loadDBX() {
    dbx = await api.get("/api/dbx").catch(() => null);
  }

  function dbxState() {
    if (!settings.dbx_enabled) return h("span", { class: "chip" }, "Mati");
    if (!dbx) return h("span", { class: "chip err" }, "Tidak diketahui");
    if (dbx.ready) return h("span", { class: "chip ok" }, "Siap");
    if (dbx.pull.error) return h("span", { class: "chip err" }, "Gagal");
    return h("span", { class: "chip" }, "Mengunduh…");
  }

  // DBX: where it opens and whether it may. Without a hosting domain it can only sit on the panel's own address.
  function dbxCard() {
    const hosts = hosting.enabled();
    const domain = h("input", { class: "f mono", id: "dbx-domain", "aria-label": "Alamat DBX", spellcheck: "false", value: settings.dbx_domain || (hosts[0] ? `dbx.${hosts[0]}` : ""), disabled: !hosts.length && !settings.dbx_domain });
    const patch = (on) => ({ dbx_enabled: on, dbx_domain: on ? domain.value.trim().toLowerCase() : "" });
    const sw = h("button", { class: "sw", id: "dbx-sw", type: "button", role: "switch", "aria-checked": String(settings.dbx_enabled), "aria-label": "Buka database di DBX" });
    sw.addEventListener("click", () => {
      const on = !settings.dbx_enabled;
      act(sw, async () => {
        await save(null, patch(on), on ? "DBX dinyalakan" : "DBX dimatikan");
        await watchDBX();
      });
    });
    const saveDomain = h("button", { class: "btn dark", type: "button" }, dbx?.pull.error ? "Coba lagi" : "Simpan alamat");
    saveDomain.addEventListener("click", () => act(saveDomain, async () => {
      await save(null, patch(true), "Setelan DBX disimpan");
      await watchDBX();
    }));
    const p = dbx?.pull;
    const loading = settings.dbx_enabled && dbx && !dbx.ready;
    const onPanel = !settings.dbx_domain && (settings.dbx_enabled || !hosts.length);
    const body = [
      h("div", { class: "setting" }, h("div", {}, h("b", {}, "Buka database di DBX"), h("div", { class: "d" }, "Saat dinyalakan, server mengunduh image DBX (sekitar 430 MB). Paling banyak 3 pengguna bersamaan, masing-masing 256 MB RAM di luar kuota.")), h("div", { class: "ctl" }, sw)),
      loading && p.active ? h("div", { class: "fld", id: "dbx-pull" }, h("label", {}, p.total ? `Mengunduh image: ${size(p.done / MB)} dari ${size(p.total / MB)}` : "Mengunduh image…"), bar(pct(p.done, p.total))) : null,
      loading && p.error ? h("div", { class: "gnote", id: "dbx-error" }, icon("triangle-alert"), h("span", {}, p.error)) : null,
      field("Alamat DBX", domain, hosts.length || settings.dbx_domain ? "Satu nama di bawah domain hosting yang aktif. Mengganti alamat menutup DBX yang sedang dipakai." : "Daftarkan domain hosting dulu supaya DBX mendapat alamat sendiri."),
      onPanel ? h("div", { class: "gnote", id: "dbx-risk" }, icon("triangle-alert"), h("span", {}, "Tanpa domain hosting, DBX dibuka di alamat panel ini juga. Celah keamanan di DBX bisa ikut membahayakan panel; pakai domain hosting bila memungkinkan.")) : null,
    ];
    return h("section", { class: "card", id: "dbxcard" }, h("header", {}, h("div", {}, h("h3", {}, "DBX"), h("p", {}, "Klien database di browser. Tiap pengguna hanya melihat databasenya sendiri.")), h("div", { class: "r" }, dbxState())), h("div", { class: "bd" }, body), settings.dbx_enabled ? h("footer", {}, saveDomain) : null);
  }

  // Follows the image download more closely than the page's own polling does.
  let watching = false;
  async function watchDBX() {
    dbx = await api.get("/api/dbx");
    paintDBX();
    if (watching) return;
    watching = true;
    try {
      while (view.isConnected && settings.dbx_enabled && !dbx.ready && !dbx.pull.error) {
        await new Promise((r) => setTimeout(r, 1500));
        dbx = await api.get("/api/dbx");
        paintDBX();
      }
    } catch {
      // the page's polling picks it up again
    } finally {
      watching = false;
    }
  }

  function paintDBX() {
    const old = view.querySelector("#dbxcard");
    if (old && !(old.contains(document.activeElement) && document.activeElement.matches("input"))) old.replaceWith(dbxCard());
  }

  // Image deploys: the allowlist is the server owner's decision and only changes from the command line.
  function imageCard() {
    const allow = st?.images_allowlist || [];
    const max = h("input", { class: "f", id: "img-max", type: "number", min: "1", max: "20000", "aria-label": "Batas ukuran image (MB)", value: String(settings.image_max_mb), style: { "max-width": "160px" } });
    const saveMax = h("button", { class: "btn dark", type: "button" }, "Simpan batas");
    saveMax.addEventListener("click", () => save(saveMax, { image_max_mb: Number(max.value) }, "Batas ukuran image disimpan"));
    const body = [
      h("div", { class: "fld" }, h("label", {}, "Image yang diizinkan"), allow.length ? h("ul", { class: "imgallow", id: "imgallow" }, allow.map((p) => h("li", { class: "mono" }, p))) : h("p", { class: "muted", id: "imgallow" }, "Belum ada. Deploy image ditolak sampai daftar diisi."),
        h("div", { class: "hint" }, "Daftar ini hanya bisa diubah dari server, bukan dari panel. Contoh: ", h("code", {}, "sudo runova panel set --images 'ghcr.io/perusahaan/*,ghcr.io/darktama/nineguard'"), ". * cocok dengan satu bagian path; tanpa tag cocok dengan semua tag. Berlaku tanpa restart.")),
      h("div", { class: "fld" }, h("label", { for: "img-max" }, "Batas ukuran per image (MB)"), max, h("div", { class: "hint" }, "Ukuran terkompresi sebagai angka dari registry; image yang lebih besar ditolak saat diperiksa.")),
      stat("container", "Image yang dipakai app", size((st?.images_bytes || 0) / MB), "tiap digest dihitung sekali", null, { id: "images" }),
    ];
    return h("section", { class: "card", id: "imgcard" }, h("header", {}, h("div", {}, h("h3", {}, "Deploy image"), h("p", {}, "Image dari registry, dengan isolasi dan kuota yang sama seperti JAR dan binary."))), h("div", { class: "bd" }, body), h("footer", {}, saveMax));
  }

  async function save(btn, patch, okMessage) {
    const next = { ...settings, ...patch };
    const run = async () => {
      settings = await api.put("/api/settings", next);
      paint();
    };
    if (!btn) return run().then(() => toast(okMessage));
    return act(btn, run, okMessage);
  }

  function paint() {
    if (!st) return;
    const content = section === "" ? [...paintStatus(), versionCard()]
      : section === "database" ? [databaseCatalog(), dbxCard()]
      : section === "migration" ? [pgCopy.node]
      : section === "integrations" ? [h("section", { class: "card" },
        h("header", {}, h("div", {}, h("h3", {}, "MCP"), h("p", {}, "Hubungkan klien ke inventaris aplikasi dan database milik akunmu."))),
        h("div", { class: "bd" }, h("a", { class: "btn", href: "#/mcp" }, icon("key-round"), "Kelola key MCP"))), telegram.node]
      : settingsCards()[section];
    fill(view, content);
  }

  async function refreshStatus() {
    [st] = await Promise.all([
      api.get("/api/server"),
      section === "network" || section === "database" ? hosting.reload() : null,
      section === "integrations" ? telegram.reload() : null,
      section === "" ? loadUpdate() : null,
      section === "database" ? loadDBX() : null,
      section === "database" ? api.get("/api/server/database-engines").then(result => { engineState = result; }) : null,
    ]);
    sub.textContent = `${st.host.hostname} · ${st.host.os} · ${st.host.arch}`;
    const focus = document.activeElement;
    if (view.contains(focus) && focus.matches("input,textarea,select")) return;
    paint();
  }

  // The hosting card can set the public IP (DNS suggestion): reload the form with it.
  const onSettings = async () => {
    settings = await api.get("/api/settings");
    await refreshStatus();
  };
  view.append(h("div", { class: "route-skeleton", role: "status" },
    h("span", { class: "sr" }, "Memuat setelan…"),
    h("div", { class: "card", "aria-hidden": "true" }, h("span", { class: "skel" }), h("span", { class: "skel" }))));
  let stop;
  const load = async () => {
    try {
      settings = await api.get("/api/settings");
      if (!view.isConnected) return;
      await refreshStatus();
    } catch (e) {
      fill(view, h("p", { class: "err", role: "alert" }, e.message));
      return;
    }
    if (!view.isConnected) return;
    view.classList.add("tab-enter");
    addEventListener("runova:settings", onSettings);
    if (section === "migration") void pgCopy.reload();
    if (section === "" || section === "database") stop = poll(refreshStatus, POLL_MS);
  };
  void load();
  return () => {
    stop?.();
    pgCopy.destroy();
    removeEventListener("runova:settings", onSettings);
  };
}
