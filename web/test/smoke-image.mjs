// Image deploy smoke: the admin turns the Image runtime on and sets the allowlist (CLI only) →
// Akun → Registry (add, token never shown again, rotate) → deploy page: pick Image, check
// nineguard (port, user, entrypoint) → 9router (root warning, start command, saved folder, a
// relative folder is refused by the server) → app page: change the start command and switch the
// registry credential → Server page shows the allowlist read-only with the CLI hint.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { chromium, startRunova, login, watch, check } from "./lib.mjs";

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "smoke-image-"));
const srv = await startRunova();
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const problems = watch(page, srv.url);
// The relative folder is refused by the server on purpose.
problems.allow("POST", "/api/apps", 400);
const step = (m) => console.log(`- ${m}`);
const TOKEN = "ghp_supersecrettoken123";

try {
  await login(page, srv.url, "admin", srv.adminPassword);

  step("admin: Image runtime on, allowlist set from the command line");
  const res = await fetch(`${srv.url}/api/login`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ username: "admin", password: srv.adminPassword }) });
  const cookie = res.headers.get("set-cookie").split(";")[0];
  const settings = await (await fetch(`${srv.url}/api/settings`, { headers: { cookie } })).json();
  settings.runtimes.image = true;
  const put = await fetch(`${srv.url}/api/settings`, { method: "PUT", headers: { cookie, "Content-Type": "application/json" }, body: JSON.stringify(settings) });
  check(put.status === 200, `settings put ${put.status}`);
  execFileSync(srv.bin, ["panel", "set", "--images", "ghcr.io/darktama/*,ghcr.io/decolua/9router"], { env: srv.env });

  step("Akun → Registry: add a credential, the token is not shown again");
  await page.click("button.acct");
  await page.click(".pop .item:has-text('Registry')");
  await page.waitForSelector("#reg");
  check((await page.getAttribute("#reg-token", "type")) === "password", "the token field is masked");
  await page.fill("#reg-host", "ghcr.io");
  await page.fill("#reg-user", "darktama");
  await page.fill("#reg-token", TOKEN);
  await page.click("#reg-add");
  await page.waitForSelector("#reg-list li[data-host='ghcr.io']");
  check((await page.inputValue("#reg-token")) === "", "the token field is emptied after saving");
  check(!(await page.content()).includes(TOKEN), "the token must not be anywhere in the page");
  check((await page.locator("#reg-list li[data-host='ghcr.io']").innerText()).includes("darktama"), "the row names the username");

  step("rotate the token: the dialog starts empty");
  await page.click("#reg-list li[data-host='ghcr.io'] button:has-text('Ganti token')");
  await page.waitForSelector(".dlg");
  check((await page.inputValue(".dlg [aria-label='Token baru']")) === "", "the new token field starts empty");
  await page.fill(".dlg [aria-label='Token baru']", "ghp_rotatedtoken456");
  await page.click(".dlg button[type=submit]");
  await page.waitForSelector(".toast:has-text('Token diganti')");
  check(!(await page.content()).includes("ghp_rotatedtoken456"), "the rotated token is not shown either");

  step("deploy page: choose Image, check nineguard with the credential");
  await page.goto(`${srv.url}/#/deploy`);
  await page.click("#src-image");
  await page.waitForSelector("#img-ref");
  check(await page.locator("#img-check").isDisabled(), "Periksa image waits for a reference");
  await page.fill("#img-ref", "ghcr.io/darktama/nineguard:v1.1.0");
  await page.selectOption("#img-cred", { label: "ghcr.io · darktama" });
  await page.click("#img-check");
  await page.waitForSelector(".fileok");
  check((await page.inputValue("#pt")) === "8080", `port: ${await page.inputValue("#pt")}`);
  check((await page.locator("[data-k='user']").innerText()).includes("10001"), "the review shows the image user");
  check((await page.locator("[data-k='entrypoint']").innerText()).includes("/app/nineguard"), "the review shows the entrypoint");
  check((await page.locator(".dwarn").count()) === 0, "a non-root image has no warning");
  check(!(await page.locator("#deploy").isDisabled()), `Deploy is enabled: ${await page.locator("#deploy").innerText()}`);

  step("Ganti image → 9router: root warning, start command, saved folder");
  await page.click("button:has-text('Ganti image')");
  await page.waitForSelector("#img-ref");
  await page.fill("#img-ref", "ghcr.io/decolua/9router");
  await page.click("#img-check");
  await page.waitForSelector(".dwarn");
  check((await page.locator(".dwarn").innerText()).includes("disiapkan untuk berjalan sebagai root"), "the root warning shows");
  await page.fill("#start-cmd", "node custom-server.js");
  await page.click("#d-store button:has-text('Tambah folder')");
  await page.fill("#d-store .fldlist li:last-child input.f", "storage");
  await page.click("#deploy");
  await page.waitForSelector(".err:has-text('tulis path absolut')");
  step("a relative folder is refused by the server");
  await page.fill("#d-store .fldlist li:last-child input.f", "/app/data");
  await page.click("#deploy");
  await page.waitForURL(/#\/apps\/\d+\/deployments\/\d+/);
  await page.waitForURL(/#\/apps\/\d+$/, { timeout: 20000 });
  await page.waitForSelector("#appstatus:has-text('Berjalan')", { timeout: 20000 });
  const appUrl = page.url();

  step("Lanjutan: the start command shows what was saved and can change");
  await page.goto(`${appUrl}/advanced`);
  await page.waitForSelector("#a-startcmd");
  check((await page.inputValue("#a-startcmd input")) === "node custom-server.js", `start command: ${await page.inputValue("#a-startcmd input")}`);
  await page.fill("#a-startcmd input", "node server.js");
  await page.click("#a-startcmd button:has-text('Simpan perintah')");
  await page.waitForSelector(".toast:has-text('Perintah start disimpan')");

  step("Lanjutan: switch the app's registry credential, and clear it again");
  await page.selectOption("#a-registry select", { label: "ghcr.io · darktama" });
  await page.click("#a-registry button:has-text('Simpan kredensial')");
  await page.waitForSelector(".toast:has-text('Kredensial app disimpan')");
  await page.reload();
  await page.waitForSelector("#a-registry");
  check((await page.locator("#a-registry select").evaluate((s) => s.selectedOptions[0].textContent)) === "ghcr.io · darktama", "the credential stays selected after a reload");

  step("a credential an app uses cannot be deleted");
  await page.goto(`${srv.url}/#/account`);
  await page.waitForSelector("#reg-list li[data-host='ghcr.io']");
  problems.allow("DELETE", `/api/registry-credentials/${await page.locator("#reg-list li[data-host='ghcr.io']").getAttribute("data-id")}`, 409);
  await page.click("#reg-list li[data-host='ghcr.io'] button:has-text('Hapus')");
  await page.click(".dlg button[type=submit]");
  await page.waitForSelector(".dlg .err:has-text('masih dipakai app')");
  await page.click(".dlg button:has-text('Batal')");

  step("Server: the allowlist is read-only with the command, size limit and runtime switch");
  await page.goto(`${srv.url}/#/server/runtime`);
  await page.waitForSelector("#imgcard");
  const card = await page.locator("#imgcard").innerText();
  check(card.includes("ghcr.io/darktama/*") && card.includes("ghcr.io/decolua/9router"), `allowlist: ${card}`);
  check(card.includes("sudo runova panel set --images"), "the CLI hint shows");
  check((await page.locator("#imgcard input, #imgcard textarea").count()) === 1, "only the size limit is editable");
  check((await page.inputValue("#img-max")) === "2048", `image_max_mb: ${await page.inputValue("#img-max")}`);
  await page.waitForSelector("[data-stat='images']");
  check((await page.locator("[data-stat='images']").innerText()).includes("MB"), "the total image size shows");
  check((await page.getAttribute("#rtlist [aria-label='Image Docker']", "aria-checked")) === "true", "the Image runtime switch is on");
} finally {
  await browser.close();
  const logs = srv.logs();
  await srv.stop();
  fs.rmSync(tmp, { recursive: true, force: true });
  if (problems.length) {
    console.log("problems:\n" + problems.join("\n"));
    process.exitCode = 1;
  }
  if (process.exitCode) console.log(logs.split("\n").slice(-15).join("\n"));
}
if (!process.exitCode) console.log("smoke-image: ok");
