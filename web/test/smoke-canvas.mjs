import fs from "node:fs";
import path from "node:path";
import { chromium, startRunova, login, buildSampleJar, check } from "./lib.mjs";

const srv = await startRunova();
const browser = await chromium.launch();
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } });
  await login(page, srv.url, "admin", srv.adminPassword);
  await page.getByRole("link", { name: "Canvas", exact: true }).first().click();
  await page.getByText("Canvas masih kosong").waitFor();
  const api = page.request;
  const db = await api.post(srv.url + "/api/databases", { data: { suffix: "billing" } });
  const { id, name } = await db.json();
  await api.post(srv.url + "/api/databases", { data: { suffix: "archive" } });
  const jar = buildSampleJar(srv.data);
  const upload = await api.post(srv.url + "/api/uploads", { multipart: {
    file: { name: "billing.jar", mimeType: "application/java-archive", buffer: fs.readFileSync(jar) },
  } });
  const created = await api.post(srv.url + "/api/apps", { data: {
    upload_id: (await upload.json()).id, name: "billing-api", java_version: 21, memory_mb: 512, database_id: id,
  } });
  check(created.status() === 201, "create linked app");
  await page.getByRole("button", { name: "Muat ulang canvas" }).click();
  const app = page.locator(".canvas-node").filter({ hasText: "billing-api" });
  await app.waitFor();
  check(await page.locator(".canvas-stage path").count() === 1, "one configured database link");
  check(await page.locator(".canvas-node").count() === 3, "unattached database also visible");
  check(await page.getByRole("link", { name: "Buka DBX" }).count() === 0, "DBX disabled");
  if (process.env.RUNOVA_SHOTS) await page.screenshot({ path: path.join(process.env.RUNOVA_SHOTS, "runova-canvas.png") });
  check(await page.locator('[data-count="apps"]').innerText() === "1", "sidebar count follows refreshed canvas");
  const before = await app.boundingBox();
  await page.mouse.move(before.x + 30, before.y + 30);
  await page.mouse.down();
  await page.mouse.move(before.x + 80, before.y + 50, { steps: 5 });
  await page.mouse.up();
  await page.reload();
  await app.waitFor();
  check(Math.round((await app.boundingBox()).x - before.x) === 50, "card position saved");
  await page.getByRole("button", { name: "Susun otomatis" }).click();
  check(Math.round((await app.boundingBox()).x - before.x) === 0, "reset layout");
  await page.getByLabel("Zoom canvas").selectOption("75");
  check((await app.boundingBox()).width < before.width, "zoom");
  await page.locator('.canvas-node[href="#/databases?id=' + id + '"]').click();
  await page.waitForSelector("#dbNewBtn");
  await page.locator("#connCard").getByText(name, { exact: true }).first().waitFor();
  await page.goto(srv.url + "/#/server");
  await page.click("#dbx-sw");
  await page.waitForSelector("#dbxcard .chip:has-text('Siap')");
  await page.setViewportSize({ width: 360, height: 800 });
  await page.click(".bn-more");
  await page.getByRole("button", { name: "Canvas", exact: true }).click();
  await page.getByTitle(name, { exact: true }).waitFor();
  check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "canvas fits phone");
  const [dbx] = await Promise.all([page.context().waitForEvent("page"), page.getByRole("link", { name: "Buka DBX" }).click()]);
  await dbx.waitForURL(/\/dbx\/[0-9a-f]{32}\/$/);
  check((await dbx.innerText("body")).includes("DBX tiruan"), "existing DBX session flow opens");
  console.log("smoke-canvas: ok");
} finally {
  await browser.close();
  await srv.stop();
}
