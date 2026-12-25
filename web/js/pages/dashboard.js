import * as api from "/assets/js/api.js";
import { h, icon, fill, poll, fmtSize, fmtNum, pct, bar } from "/assets/js/dom.js";
import * as session from "/assets/js/session.js";

const INTERVAL = 15000;
const HISTORY = 40;
const rate = (bytes) => fmtSize(Math.round(bytes)) + "/dtk";
const clock = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", second: "2-digit" });

const STATES = [
  ["running", "Berjalan", "--accent"],
  ["starting", "Deploy atau mulai", "--warn"],
  ["stopped", "Berhenti", "--line-2"],
  ["failed", "Gagal", "--err"],
  ["other", "Lainnya", "--faint"],
];

function stateBreakdown(counts, href) {
  const other = Math.max(0, counts.apps - counts.running - counts.starting - counts.stopped - counts.failed);
  const entries = STATES.map(([key, label, color]) => ({ label, color, value: key === "other" ? other : counts[key] }))
    .filter(entry => entry.value > 0 || entry.label !== "Lainnya");
  let from = 0;
  const stops = entries.filter(entry => entry.value > 0).map(({ color, value }) => {
    const to = from + value;
    const segment = `var(${color}) ${from / counts.apps * 100}% ${to / counts.apps * 100}%`;
    from = to;
    return segment;
  });
  const ring = h("div", { class: "dash-ring", style: {
    background: stops.length > 1 ? `conic-gradient(${stops.join(",")})` :
      stops.length ? `var(${entries.find(entry => entry.value > 0).color})` : "var(--line)",
  }, "aria-hidden": "true" }, h("span", {}, h("b", {}, fmtNum(counts.apps)), "Aplikasi"));
  const legend = h("ul", { class: "dash-legend" }, entries.map(({ label, color, value }) =>
    h("li", {}, h("i", { style: { background: `var(${color})` } }), h("span", {}, label), h("b", {}, fmtNum(value)))));
  return h("section", { class: "card dash-breakdown" },
    h("header", {}, h("h2", {}, "Status aplikasi")),
    h("div", { class: "bd" }, h("div", { class: "dash-breakdown-body" }, ring, legend),
      h("a", { class: "btn", href }, "Lihat aplikasi", icon("chevron-right"))));
}

function plot(rows, peak, className = "") {
  return h("div", { class: `dash-chart ${className}`.trim(), "aria-hidden": "true" },
    rows.map(({ values, title }) => h("span", { title }, values.map(value =>
      h("i", { style: { height: value == null ? "0%" : `${value / peak * 100}%` } })))));
}

function workspaceCounts(apps) {
  const counts = { apps: apps.length, running: 0, starting: 0, stopped: 0, failed: 0 };
  for (const { status } of apps) {
    switch (status) {
      case "deploying":
      case "starting": counts.starting++; break;
      case "running": counts.running++; break;
      case "stopped": counts.stopped++; break;
      case "failed": counts.failed++; break;
    }
  }
  return counts;
}

export async function renderDashboard(root) {
  const admin = session.isAdmin();
  const stamp = h("p", {}, admin ? "Memuat metrik server…" : "Memuat ringkasan workspace…");
  const body = h("div", { class: admin ? "pb dashboard" : "pb dashboard workspace-dashboard" });
  const refresh = h("button", { class: "btn", type: "button", "aria-label": "Perbarui metrik", onclick: () => load() }, icon("refresh-cw"), "Perbarui");
  const error = h("p", { class: "err", role: "status", hidden: true });
  root.append(h("section", {}, h("header", { class: "ph" },
    h("div", {}, h("h1", {}, "Dashboard"), stamp), h("div", { class: "acts" }, refresh)), error, body));

  let busy = false;
  let previous = null;
  let samples = [];
  let hostSamples = [];

  function updateHistory(snapshot) {
    const last = hostSamples.at(-1);
    const gap = last ? snapshot.at - last.at : 0;
    if (gap < 0 || gap > 45000) hostSamples = [];
    if (!hostSamples.length || gap >= 2000) {
      hostSamples = [...hostSamples.slice(1 - HISTORY), {
        at: snapshot.at,
        load: snapshot.load?.[0] ?? null,
        memory: snapshot.mem_total_mb ? pct(snapshot.mem_used_mb, snapshot.mem_total_mb) : null,
        disk: snapshot.disk_total_mb ? pct(snapshot.disk_used_mb, snapshot.disk_total_mb) : null,
      }];
    }
    const network = snapshot.network;
    const old = previous;
    const seconds = old ? (snapshot.at - old.at) / 1000 : 0;
    if (!network || old?.interface !== network.interface || seconds < 0 || seconds > 45) {
      previous = network ? { ...network, at: snapshot.at } : null;
      samples = [];
      return;
    }
    if (seconds < 2) return;
    previous = { ...network, at: snapshot.at };
    const rx = (network.rx_bytes - old.rx_bytes) / seconds;
    const tx = (network.tx_bytes - old.tx_bytes) / seconds;
    const packets = (network.rx_packets - old.rx_packets) / seconds;
    if (Math.min(rx, tx, packets, network.tx_packets - old.tx_packets) < 0) {
      samples = [];
      return;
    }
    const recent = samples.slice(-12).map(sample => sample.packets).sort((a, b) => a - b);
    const baseline = recent[Math.floor(recent.length / 2)];
    const spike = recent.length >= 6 && packets >= Math.max(1000, 3 * baseline);
    samples = [...samples.slice(1 - HISTORY), { at: snapshot.at, rx, tx, packets, spike }];
  }

  function total(label, value, href, detail) {
    return h("a", { class: "dash-total", href },
      h("span", {}, label, icon("chevron-right")), h("b", {}, fmtNum(value)), detail ? h("small", {}, detail) : null);
  }

  function resource(label, used, max) {
    return h("div", { class: "dash-resource" }, h("span", {}, label),
      h("b", {}, max ? `${fmtSize(used * 1048576)} / ${fmtSize(max * 1048576)}` : "Tidak tersedia"),
      max ? bar(pct(used, max)) : null);
  }

  function traffic(snapshot) {
    const network = snapshot.network;
    const sample = samples.at(-1);
    const peak = Math.max(0, ...samples.flatMap(item => [item.rx, item.tx]));
    const chart = sample ? h("figure", { class: "dash-figure" },
      plot(samples.map(item => ({
        values: [item.rx, item.tx],
        title: `${clock.format(item.at)} · Masuk ${rate(item.rx)} · Keluar ${rate(item.tx)}`,
      })), Math.max(peak, 1)),
      h("figcaption", { class: "dash-axis" },
        h("span", {}, clock.format(samples[0].at)), h("span", {}, "Puncak " + rate(peak)), h("span", {}, clock.format(sample.at)))) : null;
    const values = h("div", { class: "dash-rates" },
      h("div", {}, h("span", {}, icon("arrow-down-to-line"), "Masuk"), h("b", {}, sample ? rate(sample.rx) : "–")),
      h("div", {}, h("span", {}, icon("arrow-up"), "Keluar"), h("b", {}, sample ? rate(sample.tx) : "–")));
    return h("section", { class: "card dash-traffic" },
      h("header", {}, h("div", {}, h("h2", {}, "Trafik server"), h("p", {}, network ? "Antarmuka " + network.interface : "Antarmuka utama tidak tersedia"))),
      h("div", { class: "bd" }, network ? [
        values, sample ? chart : h("p", { class: "hint dash-wait" }, "Laju trafik muncul setelah dua sampel."),
        sample ? h("p", { class: "hint" }, `${fmtNum(Math.round(sample.packets))} paket masuk/dtk · Riwayat hingga 10 menit selama dashboard terbuka.`) : null,
      ] : h("p", { class: "hint" }, "Server belum melaporkan penghitung jaringan Linux untuk rute utama.")));
  }

  function signals(counts, network, history, at) {
    const sample = samples.at(-1);
    const spike = sample?.spike && samples.at(-2)?.spike;
    const learning = !sample || samples.length < 7;
    const headline = !network ? "Trafik tidak tersedia" : spike ? "Lonjakan paket masuk" : learning ? "Mengumpulkan trafik acuan" : "Belum terlihat lonjakan beruntun";
    return h("section", { class: "card dash-signals" }, h("header", {}, h("h2", {}, "Sinyal keamanan")),
      h("div", { class: "bd" },
        h("div", { class: spike ? "dash-signal warn" : "dash-signal" }, icon("activity"), h("div", {}, h("b", {}, headline),
          h("p", {}, spike ? "Laju paket masuk naik selama dua sampel. Periksa sumber trafik pada proxy atau penyedia jaringan." :
            "Indikator membandingkan laju paket masuk dengan sampel sebelumnya. Penyebab lonjakan perlu diperiksa."))),
        h("div", { class: "dash-signal" }, icon("lock"), h("div", {},
          h("b", {}, `${fmtNum(counts.failed_logins)} login gagal`),
          h("p", {}, `${fmtNum(counts.failed_login_ips)} IP tercatat dalam 15 menit terakhir`))),
        history?.length ? h("figure", { class: "dash-figure dash-login" },
          plot(history.map((value, i) => ({
            values: [value],
            title: `${clock.format(at - (history.length - i - 1) * 60000)} · ${fmtNum(value)} gagal`,
          })), Math.max(1, ...history), "dash-login-chart"),
          h("figcaption", { class: "dash-axis" }, h("span", {}, "15 menit lalu"),
            h("span", {}, `Puncak ${fmtNum(Math.max(...history))}/mnt`), h("span", {}, "Sekarang"))) : null,
        h("a", { class: "btn", href: "#/activity?q=aksi%3Alogin_failed&range=15m" }, "Periksa log login", icon("chevron-right"))));
  }

  function capacity(snapshot) {
    function trend(key, label, current, minimumScale, format) {
      const data = hostSamples.map(sample => sample[key]);
      const values = data.filter(value => value != null);
      return h("div", { class: "dash-trend" }, h("span", {}, label), h("b", {}, current),
        values.length ? [
          plot(hostSamples.map((sample, i) => ({
            values: [data[i]], title: data[i] == null ? "Tidak tersedia" : `${clock.format(sample.at)} · ${format(data[i])}`,
          })), Math.max(minimumScale, ...values), "dash-spark"),
          h("small", {}, `Puncak ${format(Math.max(...values))}`),
        ] : null);
    }
    const percent = (value) => fmtNum(value) + "%";
    const size = (used, total) => total ? `${fmtSize(used * 1048576)} / ${fmtSize(total * 1048576)}` : "Tidak tersedia";
    const { load, cpus, mem_used_mb: memory, mem_total_mb: memoryTotal, disk_used_mb: disk, disk_total_mb: diskTotal } = snapshot;
    return h("section", { class: "card" },
      h("header", {}, h("div", {}, h("h2", {}, "Kapasitas host"), h("p", {}, "Sampel selama dashboard terbuka"))),
      h("div", { class: "bd dash-capacity" },
        trend("load", "Beban sistem · 1 menit", load ? `${fmtNum(load[0])} pada ${cpus} core` : "Tidak tersedia", cpus, fmtNum),
        trend("memory", "RAM", size(memory, memoryTotal), 100, percent),
        trend("disk", "Disk data Runova", size(disk, diskTotal), 100, percent)));
  }

  function paint(snapshot) {
    const { counts } = snapshot;
    stamp.textContent = "Sampel " + clock.format(snapshot.at);
    fill(body, h("div", { class: "dash-totals" },
      total("Pengguna", counts.users, "#/users"),
      total("Aplikasi", counts.apps, "#/apps?all=1", `${counts.running} berjalan · ${counts.failed} gagal`),
      total("Database", counts.databases, "#/server/database", "Seluruh server")),
    h("div", { class: "dash-grid" },
      traffic(snapshot), stateBreakdown(counts, "#/apps?all=1"),
      capacity(snapshot), signals(counts, snapshot.network, snapshot.login_history, snapshot.at)));
  }

  function paintWorkspace(apps, databases) {
    const { usage } = apps;
    const counts = workspaceCounts(apps.apps);
    stamp.textContent = "Workspace " + session.displayName();
    fill(body, h("div", { class: "dash-totals" },
      total("Aplikasi", usage.apps, "#/apps", `${counts.running} berjalan`),
      total("Database", databases.used, "#/databases", `dari kuota ${fmtNum(databases.limit)}`)),
    h("div", { class: "dash-grid" }, stateBreakdown(counts, "#/apps"),
    h("section", { class: "card" }, h("header", {}, h("h2", {}, "Kuota workspace")),
      h("div", { class: "bd dash-capacity" },
        resource("Memori dialokasikan", usage.memory_mb, usage.quota.memory_mb),
        resource("Disk dialokasikan", usage.disk_mb, usage.quota.disk_mb)))));
  }

  async function load() {
    if (busy) return;
    busy = refresh.disabled = true;
    try {
      if (admin) {
        const snapshot = await api.get("/api/server/monitor");
        if (!root.isConnected) return;
        updateHistory(snapshot);
        paint(snapshot);
      } else {
        const [apps, databases] = await Promise.all([api.get("/api/apps"), api.get("/api/databases")]);
        if (!root.isConnected) return;
        paintWorkspace(apps, databases);
      }
      error.hidden = true;
    } catch (e) {
      stamp.textContent = "Metrik belum diperbarui";
      error.textContent = "Gagal mengambil metrik. " + e.message;
      error.hidden = false;
    } finally {
      busy = refresh.disabled = false;
    }
  }
  await load();
  if (root.isConnected) return poll(load, admin ? INTERVAL : 30000);
}
