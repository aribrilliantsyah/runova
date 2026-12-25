import * as api from "/assets/js/api.js";
import { h, icon, fmtBytes, fmtMB, fill } from "/assets/js/dom.js";
import { ctx } from "/assets/js/ctx.js";
import { dialog } from "/assets/js/components/dialog.js";
import * as session from "/assets/js/session.js";
import { uploader } from "/assets/js/components/uploader.js";
import { imagePick } from "/assets/js/components/imagepick.js";
import { envForm } from "/assets/js/components/envform.js";
import { dbPick } from "/assets/js/components/dbpick.js";
import { resourceCards } from "/assets/js/components/resource.js";
import { folderList } from "/assets/js/components/folders.js";
import { addressControl } from "/assets/js/components/address.js";
import { ipHost } from "/assets/js/components/iphost.js";
import { FOLLOW_KEY } from "/assets/js/components/deploytrace.js";
import { kindLogo, artifactName } from "/assets/js/kinds.js";
import { appNameError, jvmOptsError, portError, suggestName, workspaceLabel } from "/assets/js/validate.js";
import { JAVA_VERSIONS, LTS_NOTE, runtimeImage } from "/assets/js/kinds.js";

// Sizes on offer before "Atur sendiri": what most JAR and binary apps need. CPU is shared, so a size is memory and disk.
const PRESETS = [
  { id: "s", name: "Kecil", mb: 256, disk: 256, note: "Binary kecil, worker" },
  { id: "m", name: "Sedang", mb: 512, disk: 512, note: "Kebanyakan aplikasi Spring" },
  { id: "l", name: "Besar", mb: 1024, disk: 1024, note: "Aplikasi berat, banyak pengguna" },
];

/**
 * The deploy page. Two parts: upload the build (Runova reads it), then one review page with the
 * name on top, what was detected, the optional address, database and environment, the size,
 * and the advanced options folded. Deploy opens the deployment's live progress.
 */
export async function renderDeploy(root, params = {}) {
  const pending = h("div", { class: "loading", role: "status" }, "Memuat konfigurasi deploy…");
  root.append(pending);
  try {
    const project = params.id ? await api.get("/api/projects/" + encodeURIComponent(params.id)) : null;
    if (pending.isConnected) return await deployForm(pending, project);
  } catch (e) {
    if (pending.isConnected) pending.replaceWith(h("div", { class: "pb" },
      h("p", { class: "err", role: "alert" }, e.message),
      h("a", { class: "btn", href: "#/projects" }, "Kembali ke proyek")));
  }
}

async function deployForm(pending, project) {
  const user = session.current();
  const [info, appsData, dbData, hostingData, projects] = await Promise.all([api.get("/api/info"), api.get("/api/apps"), api.get("/api/databases"), api.get("/api/hosting-domains"), project ? [] : api.get("/api/projects")]);
  // Image deploys are off until an admin turns the runtime on; then the wizard offers them.
  const imageOn = info.runtimes?.image === true;
  const credentials = imageOn ? await api.get("/api/registry-credentials") : [];
  if (!pending.isConnected) return;
  const usage = appsData.usage;
  const shell = ctx.shell;
  const back = project ? "#/projects/" + project.id : "#/apps";
  if (project) shell.setCrumb([["network", "Proyek", "/projects"], [null, project.name, back.slice(1)], ["cloud-upload", "Deploy aplikasi", back.slice(1) + "/deploy"]]);

  let up = null; // the server's upload result
  let javaVersion = 0;
  let nameTouched = false;
  let createdDB = null; // a database made by a submit that then failed; reused by the retry
  let submitting = false;
  let env = null;
  let pick = null;
  let saved = null;
  let preset = "m";
  let source = "file"; // "file" or "image": what the first step takes

  const newUploader = () => uploader({
    limitMB: info.upload_limit_mb,
    onDone: (r) => {
      up = r;
      const allowed = r.allowed_java || [];
      javaVersion = allowed.includes(21) ? 21 : (allowed[0] ?? 0);
      port.value = String(r.report.port || 8080);
      port.placeholder = port.value;
      if (!nameTouched) name.value = suggestName(r.report.file_name);
      preset = r.report.kind === "jar" ? "m" : "s";
      build();
    },
    onClear: () => {
      up = null;
      javaVersion = 0;
      build();
    },
  });
  const newPicker = () => imagePick({
    credentials,
    onDone: (r) => {
      up = r;
      javaVersion = 0;
      port.value = String(r.report.port || 8080);
      port.placeholder = port.value;
      if (!nameTouched) name.value = suggestName(r.report.image_ref.split("/").pop().split(/[:@]/)[0]);
      preset = "m";
      build();
    },
    onClear: () => {
      up = null;
      build();
    },
  });
  let uploadCtl = newUploader();
  let imgCtl = newPicker();
  const current = () => (source === "image" ? imgCtl : uploadCtl);

  // Inputs that outlive a rebuild of the review (a new file keeps what the user typed).
  const name = h("input", { class: "f mono nmbig", id: "nm", "aria-label": "Nama aplikasi", autocomplete: "off", spellcheck: "false", "aria-describedby": "nm-hint nm-err" });
  name.addEventListener("input", () => { nameTouched = true; if (saved) saved.refresh(); else refresh(); });
  const nameErr = h("div", { class: "errtext", id: "nm-err", hidden: true });
  const port = h("input", { class: "f mono", id: "pt", inputmode: "numeric", "aria-describedby": "pt-hint" });
  // An emptied field means the detected (or default) port; it is sent explicitly so the app stores it.
  const effectivePort = () => (port.value.trim() ? Number(port.value) : up?.report.port || 8080);
  const jvm = h("input", { class: "f mono", id: "jopts", value: "-XX:MaxRAMPercentage=75", spellcheck: "false", autocomplete: "off" });
  jvm.addEventListener("input", () => refresh());
  const ipSw = h("button", { class: "sw", type: "button", role: "switch", "aria-checked": "true", "aria-label": "Akses lewat IP" });
  ipSw.addEventListener("click", () => ipSw.setAttribute("aria-checked", String(ipSw.getAttribute("aria-checked") !== "true")));
  const res = resourceCards({ usage, onChange: () => refresh() });
  const address = addressControl({ data: hostingData, isAdmin: user.role === "admin", publicIP: info.public_ip, onChange: () => refresh() });
  const ip = ipHost(info);

  const submitErr = h("div", { class: "err", role: "alert", hidden: true });
  const deployBtn = h("button", { class: "btn pri dbtn", id: "deploy", type: "button", disabled: true }, icon("rocket"), "Deploy");
  const missing = h("ul", { class: "dmiss", "aria-live": "polite" });
  const sumBox = h("dl", { class: "dsum" });

  const introText = h("p", {});
  const introHint = h("p", {}, "Pilih tujuan dan sumber aplikasi.");
  const intro = h("header", { class: "dintro" }, h("h1", {}, "Deploy aplikasi"), introHint);
  const uploadSec = h("section", { class: "dupload" });
  const startCmd = h("input", { class: "f mono", id: "start-cmd", "aria-label": "Perintah start", placeholder: "node server.js", spellcheck: "false", autocomplete: "off" });
  startCmd.addEventListener("input", () => refresh());
  const args = h("input", { class: "f mono", id: "args", "aria-label": "Parameter program", spellcheck: "false", autocomplete: "off" });
  const srcBtn = (id, key, mark, label, detail) => h("button", { class: "opt deploy-source", type: "button", id, "aria-pressed": String(source === key), onclick: () => setSource(key) },
    h("span", { class: "rtlogo" }, mark), h("span", {}, h("b", {}, label), h("small", {}, detail)));
  const srcSw = h("div", { class: "srcsw", role: "group", "aria-label": "Sumber aplikasi" },
    srcBtn("src-file", "file", kindLogo("jar"), "File hasil build", "JAR atau binary Linux"),
    imageOn ? srcBtn("src-image", "image", kindLogo("image"), "Image Docker", "Image dari registry") : null);
  const sourceBody = h("div", { class: "deploy-source-body" });
  const projectSelect = h("select", { class: "f", id: "deploy-project" },
    h("option", { value: "" }, "Tanpa proyek"),
    projects.map(p => h("option", { value: p.id }, p.name)));
  projectSelect.addEventListener("change", () => {
    if (projectSelect.value) location.hash = `#/projects/${projectSelect.value}/deploy`;
  });
  const destination = h("section", { class: "dsec deploy-destination" },
    project ? h("div", { class: "fld" }, h("b", {}, "Proyek"), h("a", { href: back }, project.name))
      : h("div", { class: "fld" }, h("label", { for: projectSelect.id }, "Proyek"), projectSelect,
        h("a", { href: "#/projects", class: "deploy-project-link" }, "Kelola proyek")));
  function setSource(next) {
    if (next === source) return;
    current().discard();
    source = next;
    up = null;
    uploadCtl = newUploader();
    imgCtl = newPicker();
    paintSource();
    build();
  }
  function paintSource() {
    introText.textContent = source === "image" ? "Masukkan referensi image yang diizinkan oleh admin." : "Pilih file untuk mendeteksi runtime, port, dan variabel yang dibutuhkan.";
    sourceBody.replaceChildren(introText, current().node);
    for (const b of srcSw.children) b.setAttribute("aria-pressed", String(b.id === `src-${source}`));
  }
  uploadSec.append(h("h2", {}, "Sumber aplikasi"), srcSw, sourceBody);
  const review = h("div", { class: "dreview", hidden: true });
  const steps = h("ol", { class: "deploy-steps", "aria-label": "Langkah deploy" },
    ["Sumber", "Konfigurasi", project ? "Tinjau" : "Deploy"].map(label => h("li", {}, label)));
  const rail = h("aside", { class: "drail", "aria-label": "Ringkasan deploy", hidden: true }, h("h3", {}, "Ringkasan deploy"), sumBox, missing, submitErr, deployBtn, h("a", { class: "btn ghost dcancel", href: back }, "Batal"));
  const page = h("section", { id: "v-new", class: "dpage" }, h("div", { class: "dcol" }, intro, steps, destination, uploadSec, review), rail);
  pending.replaceWith(page);
  paintSource();

  const sec = (id, title, sub, ...body) => h("section", { class: "dsec", id }, h("header", {}, h("h2", {}, title), sub ? h("p", {}, sub) : null), ...body);
  const fld = (label, input, hint, forId) => h("div", { class: "fld" }, h("label", forId ? { for: forId } : {}, label), input, hint ? h("div", { class: "hint" }, hint) : null);
  const opt = (text) => h("span", { class: "optl" }, text);

  // What Runova read from the file, editable where it matters.
  function detected() {
    const r = up.report;
    const rows = [];
    const bad = r.problems.map((p) => h("li", { class: "bad" }, icon("circle-x"), h("span", {}, p)));
    if (bad.length) return h("ul", { class: "dchecks" }, bad);
    if (r.kind === "image") return imageDetected(r);
    const kind = r.kind === "jar" ? "Aplikasi Java (JAR)" : r.kind === "static" ? "Binary Linux statis" : "Binary Linux glibc";
    rows.push(h("div", { class: "dk" }, h("span", {}, "Jenis"), h("b", {}, kind, r.main_class ? h("span", { class: "mono faint" }, ` ${r.main_class}`) : null)));
    if (r.kind === "jar") {
      const allowed = up.allowed_java || [];
      const reasons = [];
      const opts = JAVA_VERSIONS.map((v) => {
        const off = !allowed.includes(v);
        let why = "";
        if (off) {
          why = v < r.min_java ? `Butuh Java ${r.min_java} atau lebih baru` : `Java ${v} dinonaktifkan admin di server ini`;
          reasons.push(`Java ${v}: ${why}`);
        }
        return h("button", { class: "opt", type: "button", "aria-disabled": off ? "true" : null, "aria-pressed": String(!off && v === javaVersion), title: why || null, "data-java": v }, h("b", {}, String(v)), h("small", {}, off ? "Tidak cocok" : v === allowed[0] ? "minimum" : LTS_NOTE[v]));
      });
      const img = h("span", { class: "mono" }, runtimeImage({ kind: "jar", java_version: javaVersion }));
      const list = h("div", { class: "opts", id: "javaopts", role: "group", "aria-label": "Versi Java" }, opts);
      list.addEventListener("click", (e) => {
        const b = e.target.closest(".opt");
        if (!b || b.getAttribute("aria-disabled") === "true") return;
        javaVersion = Number(b.dataset.java);
        for (const o of list.children) o.setAttribute("aria-pressed", String(o === b));
        img.textContent = runtimeImage({ kind: "jar", java_version: javaVersion });
        refresh();
      });
      rows.push(h("div", { class: "fld" }, h("label", {}, "Versi Java"), list, h("div", { class: "hint" }, r.min_java ? `Butuh Java ${r.min_java} atau lebih baru. ` : "", "Image: ", img), reasons.length ? h("details", { class: "hint why" }, h("summary", {}, "Kenapa ada versi yang tidak bisa dipilih?"), h("ul", {}, reasons.map((x) => h("li", {}, x)))) : null));
    } else {
      rows.push(h("div", { class: "dk" }, h("span", {}, "Image"), h("b", { class: "mono" }, runtimeImage({ kind: r.kind }))));
    }
    const src = r.port_source === "bawaan" ? "bawaan Runova, tidak ditemukan di file" : `dari ${r.port_source}`;
    const portHint = h("span", { class: "hint", id: "pt-hint" });
    const paintPort = () => fill(portHint, "Dipakai: ", h("b", { class: "mono" }, String(effectivePort())), ` (${port.value.trim() ? "diisi sendiri" : src}). Port yang dibuka aplikasi di dalam container; Runova mengisi PORT${r.kind === "jar" ? " dan SERVER_PORT" : ""} dengan nilai ini, dan setiap deploy ulang memakai nilai yang sama. Bukan port akses IP.`);
    paintPort();
    port.oninput = () => { paintPort(); refresh(); };
    rows.push(fld("Port aplikasi (di dalam container)", h("div", { class: "portrow" }, port, portHint), null, "pt"));
    return h("div", { class: "ddet" }, rows);
  }

  // What an image will run: the review the user reads before deploying.
  function imageDetected(r) {
    const row = (k, label, value, cls = "mono") => h("div", { class: "dk", "data-k": k }, h("span", {}, label), h("b", { class: cls }, value));
    const src = r.port_source === "bawaan" ? "bawaan Runova, image tidak menyebut EXPOSE" : "dari EXPOSE image";
    const portHint = h("span", { class: "hint", id: "pt-hint" });
    const paintPort = () => fill(portHint, "Dipakai: ", h("b", { class: "mono" }, String(effectivePort())), ` (${port.value.trim() ? "diisi sendiri" : src}). Port yang dibuka aplikasi di dalam container; Runova mengisi PORT dengan nilai ini.`);
    paintPort();
    port.oninput = () => { paintPort(); refresh(); };
    return h(
      "div",
      { class: "ddet" },
      row("kind", "Jenis", "Image Docker", ""),
      row("ref", "Image", `${r.image_ref}`),
      row("digest", "Digest", r.digest),
      row("user", "User", r.image_user || "root (bawaan image)"),
      row("entrypoint", "Entrypoint", r.entrypoint?.join(" ") || "–"),
      row("cmd", "Cmd", r.cmd?.join(" ") || "–"),
      row("workdir", "Folder kerja", r.working_dir || "/"),
      r.warnings?.length ? h("ul", { class: "dchecks dwarn" }, r.warnings.map((w) => h("li", {}, icon("triangle-alert"), h("span", {}, w)))) : null,
      fld("Port aplikasi (di dalam container)", h("div", { class: "portrow" }, port, portHint), null, "pt"),
    );
  }

  function sizes() {
    const max = (opts) => opts[opts.length - 1] ?? 0;
    const fitsPreset = (p) => max(res.memOpts) >= p.mb && max(res.diskOpts) >= Math.min(p.disk, 64);
    if (preset !== "c" && !fitsPreset(PRESETS.find((p) => p.id === preset))) preset = PRESETS.filter(fitsPreset).pop()?.id || "c";
    const custom = h("details", { class: "dcustom", open: preset === "c" }, h("summary", {}, "Atur sendiri"), res.node);
    const btns = PRESETS.map((p) => {
      const ok = fitsPreset(p);
      const b = h("button", { class: "opt preset", type: "button", "aria-pressed": String(preset === p.id), "aria-disabled": ok ? null : "true", title: ok ? null : "Melebihi sisa kuota", "data-size": p.id },
        h("b", {}, p.name), h("small", {}, `Memori ${fmtMB(p.mb)} · disk ${fmtMB(Math.min(p.disk, max(res.diskOpts)))}`), h("small", { class: "pn" }, ok ? p.note : "Melebihi sisa kuota"));
      b.addEventListener("click", () => {
        if (!ok) return;
        preset = p.id;
        res.set(p.mb, p.disk);
        custom.open = false;
        for (const x of btns) x.setAttribute("aria-pressed", String(x === b));
      });
      return b;
    });
    custom.addEventListener("toggle", () => {
      if (!custom.open) return;
      preset = "c";
      for (const x of btns) x.setAttribute("aria-pressed", "false");
      refresh();
    });
    const cur = PRESETS.find((p) => p.id === preset);
    if (cur) res.set(cur.mb, cur.disk);
    const q = usage.quota;
    return [h("div", { class: "presets", role: "group", "aria-label": "Ukuran" }, btns), h("p", { class: "hint" }, `Sisa kuotamu: ${fmtMB(Math.max(q.memory_mb - usage.memory_mb, 0))} memori dan ${fmtMB(Math.max(q.disk_mb - usage.disk_mb, 0))} disk. Disk menampung isi folder kerja aplikasi, termasuk file unggahan. CPU tidak perlu dipilih: semua aplikasi memakai seluruh core server bersama. Bisa diubah kapan saja setelah deploy.`), custom];
  }

  // Where the app's files are kept: the detected folders, ticked, and any the user adds.
  function storage() {
    const n = saved.value().length;
    const image = up.report.kind === "image";
    const lead = image ? h("p", { class: "hint" }, "Isi image tidak tersimpan saat deploy ulang. Folder yang aplikasi tulis harus disimpan; tulis path absolut, misalnya /app/data atau /data/storage. Folder VOLUME image wajib disimpan. Folder kerja ", h("span", { class: "mono", id: "d-store-ws" }, `${name.value || "aplikasi"}/`), " ada di bawah /data.") : h("p", { class: "hint" }, "Folder kerja aplikasi (", h("span", { class: "mono", id: "d-store-ws" }, `${name.value || "aplikasi"}/`), ") tersimpan di server dan tidak hilang saat deploy ulang. Path relatif seperti ./storage sudah ada di dalamnya; path absolut seperti /app/storage di-mount otomatis dari sana.");
    return h(
      "details",
      { class: "dsec dadv", id: "d-store", open: n > 0 || image },
      h("summary", {}, h("h2", {}, "Folder tersimpan"), h("span", { class: "hint", id: "d-store-sum" }, storeSummary())),
      h("div", { class: "dadv-bd" }, lead, saved.node, h("div", { class: "fldadd" }, saved.addButton)),
    );
  }
  function storeSummary() {
    const list = saved?.value() || [];
    if (!list.length) return "Tidak ada yang terdeteksi";
    return list.map((f) => workspaceLabel(name.value || "aplikasi", f)).join(", ");
  }

  function advanced() {
    const r = up.report;
    return h(
      "details",
      { class: "dsec dadv", id: "d-adv" },
      h("summary", {}, h("h2", {}, "Lanjutan"), h("span", { class: "hint" }, "Akses IP untuk pengujian")),
      h(
        "div",
        { class: "dadv-bd" },
        h("div", { class: "setting" }, h("div", {}, h("b", {}, "Akses lewat IP"), h("div", { class: "d" }, "Buka di ", h("span", { class: "mono" }, `${ip.host}:<port>`), ip.local ? " (jaringan lokal server)" : "", " untuk mencoba sebelum domain siap.")), h("div", { class: "ctl" }, ipSw)),
        h("p", { class: "hint" }, "Mode deploy tanpa jeda bisa dinyalakan di tab Lanjutan aplikasi setelah deploy pertama."),
      ),
    );
  }

  // What the program is started with: arguments, and for a JAR the JVM's options too.
  function params() {
    const isJar = up.report.kind === "jar";
    args.placeholder = isJar ? "--spring.profiles.active=prod" : `serve --listen :${effectivePort()}`;
    return sec(
      "d-cmd",
      ["Parameter ", opt("opsional")],
      isJar ? "Mengatur RAM Java, properti, dan parameter aplikasi saat dijalankan." : "Ditambahkan di belakang nama program saat dijalankan, seperti di terminal.",
      isJar ? fld("Opsi JVM", jvm, "RAM dan properti Java, sebelum -jar. Contoh: -Xmx256m -Dnama=nilai. Bawaannya, heap memakai 75% memori aplikasi.", "jopts") : null,
      fld("Parameter program", args, "Spasi memisahkan kata; kutip \" atau ' mengelompokkan. Variabel seperti $PORT tidak diganti: tulis angkanya, sama dengan port aplikasi. Simpan password di Environment, bukan di sini.", "args"),
    );
  }

  function build() {
    const has = Boolean(up);
    setStep(has ? 1 : 0);
    page.classList.toggle("has", has);
    introHint.textContent = has ? "Periksa runtime, database, dan kebutuhan resource." : "Pilih tujuan dan sumber aplikasi.";
    if (!project) projectSelect.disabled = has;
    review.hidden = rail.hidden = !has;
    shell.mbar.deploy.style.setProperty("display", has ? "" : "none");
    if (!has) {
      env = pick = null;
      review.replaceChildren();
      refresh();
      return;
    }
    const r = up.report;
    pick = dbPick({ databases: dbData.databases, used: dbData.used, limit: dbData.limit, username: user.username, pgDown: dbData.pg_down, createDisabled: dbData.create_disabled, dbEnv: up.db_env || [], onChange: () => { env.setAuto(pick.auto()); refresh(); } });
    env = envForm({ detected: r.env, onChange: () => refresh(), foldOptional: true });
    saved = folderList({ appName: () => name.value || "aplikasi", detected: r.folders || [], onChange: () => refresh() });
    env.setAuto(pick.auto());
    const usable = !r.problems.length;
    fill(
      review,
      h(
        "section",
        { class: "dsec dname" },
        h("label", { for: "nm" }, "Nama aplikasi"),
        name,
        nameErr,
        h("div", { class: "hint", id: "nm-hint" }, "Huruf kecil, angka, dan tanda hubung. Dipakai di alamat dan di daftar aplikasi."),
      ),
      sec("d-run", "Terdeteksi dari file", usable ? "Periksa dan ubah bila perlu." : "File ini belum bisa dijalankan di server ini.", detected()),
      usable ? [
        r.kind === "image" ? sec("d-cmd", ["Perintah start ", opt("opsional")], "Kosong: Runova menjalankan entrypoint dan cmd bawaan image. Isi bila image butuh root untuk entrypoint-nya; perintah ini menggantikan entrypoint dan cmd, ditulis seperti di terminal.", h("div", { class: "fld" }, startCmd, h("div", { class: "hint" }, "Contoh: node custom-server.js. Spasi memisahkan kata; kutip \" atau ' mengelompokkan."))) : params(),
        sec("d-addr", ["Alamat ", opt("opsional")], "Subdomain siap pakai tanpa mengatur DNS. Bisa ditambah nanti.", address.node),
        sec("d-db", ["Database ", opt("opsional")], "PostgreSQL untuk aplikasi ini. Variabel koneksinya diisi otomatis.", pick.node),
        sec("d-env", "Environment", env.missing().length ? "Isi variabel bertanda * sebelum deploy." : "Variabel yang dibaca aplikasi saat berjalan.", env.node),
        sec("d-size", "Ukuran", "Memori dan disk dari kuota akunmu.", ...sizes()),
        storage(),
        advanced(),
      ] : null,
    );
    refresh();
  }

  // Rules: every reason Deploy is not ready yet, with the section that fixes it.
  function problems() {
    const out = [];
    if (!up) return [{ at: "", text: source === "image" ? "Periksa image" : "Unggah file" }];
    if (up.report.problems.length) return [{ at: "d-run", text: "File ini tidak bisa dijalankan" }];
    const nameBad = appNameError(name.value);
    if (nameBad) out.push({ at: "nm", text: name.value ? nameBad : "Isi nama aplikasi" });
    if (up.report.kind === "jar") {
      if (!javaVersion) out.push({ at: "d-run", text: "Pilih versi Java" });
      const j = jvmOptsError(jvm.value.trim());
      if (j) out.push({ at: "d-cmd", text: j });
    }
    const pe = portError(effectivePort());
    if (pe) out.push({ at: "d-run", text: pe });
    if (env && pick) {
      const dbErr = pick.error();
      if (dbErr) out.push({ at: "d-db", text: dbErr });
      for (const n of env.missing()) out.push({ at: "d-env", text: `Isi ${n}` });
      const ne = env.nameError();
      if (ne) out.push({ at: "d-env", text: ne });
    }
    if (!res.fits()) out.push({ at: "d-size", text: "Kuota memori atau disk habis" });
    const fe = saved?.error();
    if (fe) out.push({ at: "d-store", text: fe });
    if (usage.apps >= usage.quota.apps) out.push({ at: "d-size", text: `Kuota aplikasi habis (${usage.apps} dari ${usage.quota.apps})` });
    const addrBad = address.error();
    if (addrBad) out.push({ at: "d-addr", text: addrBad });
    if (address.checking()) out.push({ at: "d-addr", text: "Memeriksa alamat" });
    return out;
  }

  function refresh() {
    const rep = up?.report;
    const bad = name.value ? appNameError(name.value) : "";
    nameErr.textContent = bad;
    nameErr.hidden = !bad;
    name.setAttribute("aria-invalid", String(Boolean(bad)));

    const addr = address.value();
    const runtime = !rep ? "–" : rep.kind === "image" ? "Image Docker" : rep.kind === "jar" ? (javaVersion ? `Java ${javaVersion}` : "–") : rep.kind === "static" ? "Binary statis" : "Binary glibc";
    const rowsum = (k, v, cls) => [h("dt", {}, k), h("dd", cls ? { class: cls } : {}, v)];
    fill(
      sumBox,
      rep ? h("div", { class: "dfile" }, h("span", { class: "lgbox" }, kindLogo(rep.kind || "static", rep.language)), h("div", {}, h("b", { class: "mono" }, name.value || "–"), h("small", { class: "mono" }, `${artifactName(rep) || rep.image_ref} · ${fmtBytes(rep.size)}`))) : null,
      rowsum("Runtime", runtime),
      rowsum("Port aplikasi", rep ? String(effectivePort()) : "–", "mono"),
      rowsum("Alamat", addr ? (addr.host || `${addr.label}.${(hostingData.domains || []).find((d) => d.id === addr.hosting_domain_id)?.name.replace(/^\*\./, "") || ""}`) : "Belum ada", addr ? "mono" : "muted"),
      rowsum("Database", pick ? pick.label() : "–", pick && pick.choice() !== "none" ? "mono" : ""),
      rowsum("Ukuran", `Memori ${fmtMB(res.memory())} · disk ${fmtMB(res.disk())}`),
      rowsum("Folder", saved && saved.value().length ? saved.value().map((f) => workspaceLabel(name.value || "aplikasi", f)).join(", ") : "–", saved && saved.value().length ? "mono" : ""),
    );
    const sumEl = document.getElementById("d-store-sum");
    if (sumEl) sumEl.textContent = storeSummary();
    const wsEl = document.getElementById("d-store-ws");
    if (wsEl) wsEl.textContent = `${name.value || "aplikasi"}/`;
    const list = problems();
    fill(missing, list.length ? [h("li", { class: "dmh" }, "Sebelum deploy:"), list.map((p) => h("li", {}, h("button", { type: "button", onclick: () => jump(p.at) }, icon("circle"), p.text)))] : h("li", { class: "dok" }, icon("circle-check"), "Semua siap. Deploy membangun container dan menyalakannya."));
    const ready = list.length === 0 && !submitting;
    deployBtn.disabled = !ready;
    // On phones the bar button stays usable: while something is missing it names it and jumps there.
    shell.mbar.deploy.disabled = submitting;
    shell.mbar.deploy.classList.toggle("pending", list.length > 0);
    const label = submitting ? "Memulai deploy…" : list.length ? `Deploy (${list.length} belum siap)` : project ? "Tinjau deploy" : "Deploy";
    fill(deployBtn, icon("rocket"), label);
    fill(shell.mbar.deploy, icon(list.length && !submitting ? "circle-alert" : "rocket"), h("span", { class: "mlabel" }, list.length && !submitting ? list[0].text : label));
  }

  function jump(at) {
    const el = at && document.getElementById(at);
    if (!el) return;
    if (el.tagName === "DETAILS") el.open = true;
    el.scrollIntoView({ block: "start", behavior: "smooth" });
    const focus = el.matches("input,select,textarea,button") ? el : el.querySelector("input:not([type=hidden]):not([hidden]),select,textarea");
    setTimeout(() => focus?.focus({ preventScroll: true }), 250);
  }

  async function submit() {
    const list = problems();
    if (list.length || submitting) {
      if (list.length) jump(list[0].at);
      return;
    }
    submitting = true;
    setStep(2);
    submitErr.hidden = true;
    deployBtn.setAttribute("aria-busy", "true");
    refresh();
    try {
      let databaseId = null;
      if (pick.choice() === "new") {
        createdDB ??= await api.post("/api/databases", { suffix: pick.suffix(), project_id: project?.id });
        databaseId = createdDB.id;
      } else if (pick.choice() !== "none") {
        databaseId = pick.choice();
      }
      const body = {
        project_id: project?.id,
        upload_id: up.id,
        name: name.value,
        internal_port: effectivePort(),
        memory_mb: res.memory(),
        disk_mb: res.disk(),
        folders: saved.value(),
        ip_access: ipSw.getAttribute("aria-checked") === "true",
        env: env.entries(),
        database_id: databaseId,
      };
      if (up.report.kind === "jar") {
        body.java_version = javaVersion;
        body.jvm_opts = jvm.value.trim();
      }
      body.start_cmd = (up.report.kind === "image" ? startCmd : args).value.trim();
      if (up.report.kind === "image") {
        body.registry_credential_id = imgCtl.credentialId();
      }
      const created = await api.post("/api/apps", body);
      const id = created.app.id;
      const addrValue = address.value();
      let addrError = "";
      if (addrValue) {
        try {
          await api.post(`/api/apps/${id}/domains`, addrValue);
        } catch (e) {
          addrError = e.message;
        }
      }
      up = null;
      current().release();
      try {
        sessionStorage.setItem(FOLLOW_KEY, JSON.stringify({ id: created.deployment.id, addrError }));
      } catch {
        // storage blocked: the progress page still works, without the jump to Umum
      }
      location.hash = `#/apps/${id}/deployments/${created.deployment.id}`;
    } catch (e) {
      submitErr.replaceChildren(icon("circle-alert"), h("span", {}, e.message));
      submitErr.hidden = false;
      submitErr.scrollIntoView({ block: "nearest" });
    } finally {
      submitting = false;
      if (up) setStep(1);
      deployBtn.removeAttribute("aria-busy");
      refresh();
    }
  }
  function setStep(index) {
    for (const [i, step] of Array.from(steps.children).entries()) {
      if (i === index) step.setAttribute("aria-current", "step");
      else step.removeAttribute("aria-current");
    }
  }

  async function reviewDeploy() {
    if (!project || problems().length || submitting) return submit();
    setStep(2);
    const approved = await dialog({
      title: "Tinjau deploy",
      body: [h("p", {}, project.name), sumBox.cloneNode(true)],
      submit: "Mulai deploy",
      cancel: "Kembali ke konfigurasi",
    });
    if (!page.isConnected) return;
    setStep(1);
    if (approved) await submit();
  }
  deployBtn.addEventListener("click", reviewDeploy);

  // Phones: the bottom bar carries Batal and Deploy.
  shell.mbar.next.style.setProperty("display", "none");
  shell.mbar.prevText.textContent = "Batal";
  shell.mbar.prev.onclick = () => (location.hash = back);
  shell.mbar.deploy.onclick = reviewDeploy;
  build();

  return () => {
    shell.mbar.prev.onclick = shell.mbar.next.onclick = shell.mbar.deploy.onclick = null;
    shell.mbar.next.style.removeProperty("display");
    shell.mbar.deploy.style.removeProperty("display");
    fill(shell.mbar.deploy, icon("rocket"), "Deploy");
    shell.mbar.deploy.classList.remove("pending");
    uploadCtl.discard();
    imgCtl.discard();
  };
}
