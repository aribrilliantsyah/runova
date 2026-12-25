// DBX smoke with a fake DBX: off by default (no button) → the admin turns it on without a hosting
// domain (warning, image download, DBX below the panel's address, in a new tab) → registers a
// hosting domain and moves DBX there (one-time address, hosting domain locked) → Aktivitas → off.
// Screenshots go to RUNOVA_SHOTS when it is set.
import path from "node:path";
import { chromium, startRunova, login, watch, check } from "./lib.mjs";

const srv = await startRunova();
const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await ctx.newPage();
const problems = watch(page, srv.url);
problems.allow("PUT", "/api/settings", 400); // an address outside the hosting domains, on purpose
const step = (m) => console.log(`- ${m}`);
const shot = (name, p = page) => process.env.RUNOVA_SHOTS && p.screenshot({ path: path.join(process.env.RUNOVA_SHOTS, `dbx-${name}.png`), fullPage: true });

try {
  await login(page, srv.url, "admin", srv.adminPassword);
  const cookie = (await ctx.cookies()).map((c) => `${c.name}=${c.value}`).join("; ");
  const call = (method, p, body) => fetch(`${srv.url}${p}`, { method, headers: { cookie, "Content-Type": "application/json" }, body: body && JSON.stringify(body) });

  step("off by default: no button");
  check((await call("POST", "/api/databases", { suffix: "billing" })).status === 201, "create database");
  await page.goto(`${srv.url}/#/databases`);
  await page.waitForSelector("[data-db]");
  check((await page.locator("#dbxOpen").count()) === 0, "no DBX button while it is off");

  step("turn it on without a hosting domain: warned, then ready");
  await page.goto(`${srv.url}/#/server/database`);
  await page.waitForSelector("#dbxcard #dbx-risk");
  check(await page.locator("#dbx-domain").isDisabled(), "no address to fill in without a hosting domain");
  await page.click("#dbx-sw");
  await page.waitForSelector("#dbxcard .chip:has-text('Siap')");
  await shot("server");

  step("the button opens a new tab that becomes DBX");
  await page.goto(`${srv.url}/#/databases`);
  await page.waitForSelector("#dbxNote:visible");
  await shot("databases");
  const [tab] = await Promise.all([ctx.waitForEvent("page"), page.click("#dbxOpen")]);
  await tab.waitForURL(/\/dbx\/[0-9a-f]{32}\/$/);
  check((await tab.innerText("body")).includes("DBX tiruan"), "DBX's page is shown");
  check(await tab.evaluate(() => window.opener === null), "the new tab must not reach the panel's window");
  await tab.close();

  step("with a hosting domain DBX moves to its own address");
  check((await call("POST", "/api/hosting-domains", { name: "porto.example.id", reserved: "" })).status < 300, "register hosting domain");
  await page.goto(`${srv.url}/#/server/database`);
  await page.waitForFunction(() => document.querySelector("#dbx-domain")?.value === "dbx.porto.example.id");
  await page.fill("#dbx-domain", "dbx.lain.id");
  await page.click("#dbxcard footer button");
  await page.waitForSelector(".toast:has-text('domain hosting')");
  await page.fill("#dbx-domain", "dbx.porto.example.id");
  await page.click("#dbxcard footer button");
  await page.waitForSelector(".toast:has-text('Setelan DBX disimpan')");
  await page.waitForFunction(() => !document.querySelector("#dbx-risk"));
  const { url } = await (await call("POST", "/api/dbx")).json();
  check(/^https:\/\/dbx\.porto\.example\.id\/open\?t=[0-9a-f]{64}$/.test(url), `address: ${url}`);
  const [host] = await (await call("GET", "/api/hosting-domains")).json().then((v) => v.domains);
  check((await call("DELETE", `/api/hosting-domains/${host.id}`)).status === 409, "the hosting domain DBX uses cannot be removed");

  step("narrow screens do not scroll sideways; Aktivitas names it");
  await page.setViewportSize({ width: 360, height: 800 });
  for (const p of ["databases", "server/database"]) {
    await page.goto(`${srv.url}/#/${p}`);
    await page.waitForSelector(p === "server/database" ? "#dbxcard" : "#dbxOpen");
    const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    check(over <= 0, `${p} scrolls sideways by ${over}px`);
    await shot(`${p.replace("/", "-")}-360`);
  }
  await page.goto(`${srv.url}/#/activity`);
  await page.waitForSelector("text=Database dibuka di DBX");

  step("turned off: the button is gone");
  await page.goto(`${srv.url}/#/server/database`);
  await page.click("#dbx-sw");
  await page.waitForSelector(".toast:has-text('DBX dimatikan')");
  await page.goto(`${srv.url}/#/databases`);
  await page.waitForSelector("[data-db]");
  check((await page.locator("#dbxOpen").count()) === 0, "no DBX button after turning it off");

  check(problems.length === 0, problems.join("; "));
  console.log("smoke-dbx: ok");
} catch (e) {
  console.error(e);
  console.error(srv.logs().slice(-3000));
  process.exitCode = 1;
} finally {
  await browser.close();
  await srv.stop();
}
