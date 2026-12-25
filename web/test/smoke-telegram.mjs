// Telegram smoke against a fake Telegram: no bot yet → the admin sets one (a wrong token is refused,
// the token is never shown again) → connect with the link → the account is shown → disconnect →
// remove the bot. Narrow screens do not scroll sideways. Screenshots go to RUNOVA_SHOTS when set.
import path from "node:path";
import { createServer } from "node:http";
import { chromium, startRunova, login, watch, check } from "./lib.mjs";

const TOKEN = "4242:abcdefghijklmnopqrstuvwxyz012345";
const sent = [];
let updates = [];
const tg = createServer(async (req, res) => {
  let raw = "";
  for await (const c of req) raw += c;
  const body = JSON.parse(raw || "{}");
  const method = req.url.split("/").pop();
  const answer = (v) => res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify(v));
  if (!req.url.startsWith(`/bot${TOKEN}/`)) return answer({ ok: false, error_code: 401, description: "Unauthorized" });
  if (method === "getMe") return answer({ ok: true, result: { id: 4242, username: "runova_test_bot" } });
  if (method === "sendMessage") sent.push(body.text);
  if (method === "getUpdates") {
    updates = updates.filter((u) => u.update_id >= body.offset);
    await new Promise((r) => setTimeout(r, 100));
    return answer({ ok: true, result: updates });
  }
  answer({ ok: true, result: {} });
});
await new Promise((r) => tg.listen(0, "127.0.0.1", r));
const srv = await startRunova({ env: { RUNOVA_TELEGRAM_API: `http://127.0.0.1:${tg.address().port}` } });
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const problems = watch(page, srv.url);
problems.allow("PUT", "/api/telegram/bot", 400); // the wrong token, on purpose
const step = (m) => console.log(`- ${m}`);
const shot = (name) => process.env.RUNOVA_SHOTS && page.screenshot({ path: path.join(process.env.RUNOVA_SHOTS, `tg-${name}.png`), fullPage: true });

try {
  await login(page, srv.url, "admin", srv.adminPassword);
  step("no bot yet");
  await page.click("button.acct");
  await page.click(".pop .item:has-text('Notifikasi Telegram')");
  await page.waitForSelector("#tg:has-text('belum dipasang')");

  step("admin sets the bot; a wrong token is refused and the right one is not shown again");
  await page.goto(`${srv.url}/#/server/integrations`);
  await page.fill("#tg-token", "4242:tokenyangsalahtapibentuknyabenar");
  await page.click("#tg-save");
  await page.waitForSelector(".toast:has-text('Token ditolak')");
  await page.fill("#tg-token", TOKEN);
  await page.click("#tg-save");
  await page.waitForSelector("#tg-bot:has-text('@runova_test_bot')");
  check((await page.inputValue("#tg-token")) === "" && !(await page.content()).includes(TOKEN), "the token is gone from the page");
  await shot("server");

  step("connect with the link");
  await page.goto(`${srv.url}/#/telegram`);
  await page.click("#tg-link");
  const href = await page.getAttribute("#tg-open", "href");
  const code = /^https:\/\/t\.me\/runova_test_bot\?start=([0-9a-f]{64})$/.exec(href)?.[1];
  check(code, `link: ${href}`);
  await shot("link");
  updates.push({ update_id: 5, message: { text: `/start ${code}`, chat: { id: 77, type: "private" }, from: { username: "budi_tele", first_name: "Budi" } } });
  await page.waitForSelector("#tg:has-text('@budi_tele')");
  check(sent.some((t) => t.includes("Terhubung ke akun Runova")), `answers: ${sent}`);
  await shot("linked");

  step("narrow screens");
  await page.setViewportSize({ width: 360, height: 800 });
  for (const p of ["telegram", "server/integrations"]) {
    await page.goto(`${srv.url}/#/${p}`);
    await page.waitForSelector(p === "telegram" ? "#tg-off" : "#tg-bot");
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    check(over <= 0, `${p} scrolls sideways by ${over}px`);
    await shot(`${p.replace("/", "-")}-360`);
  }

  step("disconnect, then remove the bot");
  await page.goto(`${srv.url}/#/telegram`);
  await page.click("#tg-off");
  await page.waitForSelector("#tg:has-text('Belum terhubung')");
  await page.goto(`${srv.url}/#/server/integrations`);
  await page.click("#tg-remove");
  await page.click(".dlg button[type=submit]");
  await page.waitForSelector("#tgcard label:has-text('Token bot')");
  check(!srv.logs().includes(TOKEN), "the token must not be in the server's log");
  check(problems.length === 0, problems.join("; "));
  console.log("smoke-telegram: ok");
} catch (e) {
  console.error(e);
  console.error(srv.logs().slice(-3000));
  process.exitCode = 1;
} finally {
  await browser.close();
  await srv.stop();
  tg.close();
  tg.closeAllConnections();
}
