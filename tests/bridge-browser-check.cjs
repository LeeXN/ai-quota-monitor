// Integration check: run with AQM_PLAYWRIGHT, AQM_EDGE and AQM_TEST_DIR set.
// Uses a disposable browser profile and a mocked Gemini endpoint.
const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const fs = require("node:fs");
const path = require("node:path");
const crypto = require("node:crypto");
const assert = require("node:assert/strict");

(async () => {
  const root = process.env.AQM_TEST_DIR;
  const extension = path.resolve(__dirname, "../internal/bridge/extension");
  const browser = await chromium.launchPersistentContext(path.join(root, "profile"), {
    executablePath: process.env.AQM_EDGE,
    headless: true,
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`],
    env: {...process.env, LOCALAPPDATA: path.join(root, "local")},
  });
  try {
    if (!browser.serviceWorkers().length) await browser.waitForEvent("serviceworker", {timeout: 15000});
    await browser.route("https://gemini.google.com/**", route => {
      if (route.request().url().includes("batchexecute")) {
        const ratios = route.request().url().includes("/u/1/") ? [.25, .18] : [.72, .34];
        const inner = [2, [[1200, ratios[0], 1, [[1900000000, 0]]], [24000, ratios[1], 2, [[1900600000, 0]]]]];
        const body = ")]}'\n25\n" + JSON.stringify([["wrb.fr", "jSf9Qc", JSON.stringify(inner), null]]) + "\n";
        return route.fulfill({status: 200, contentType: "text/plain", body});
      }
      const email = route.request().url().includes("/u/1/") ? "second@example.test" : "first@example.test";
      return route.fulfill({status: 200, contentType: "text/html", body: `<html><script>window.WIZ_global_data={SNlM0e:'fake-token',oPEP7c:'${email}'}</script><body>Gemini fixture</body></html>`});
    });
    const page = await browser.newPage();
    await page.goto("https://gemini.google.com/u/0/app");
    const secondPage = await browser.newPage();
    await secondPage.goto("https://gemini.google.com/u/1/app");
    const directory = path.join(root, "local", "ai-quota-monitor", "gemini-bridge", "readings");
    let files = [];
    for (let i = 0; i < 80; i++) {
      await page.waitForTimeout(250);
      if (fs.existsSync(directory)) files = fs.readdirSync(directory).filter(file => file.endsWith(".json"));
      if (files.length === 2) break;
    }
    assert.equal(files.length, 2, "extension did not deliver two independent accounts");
    const readings = files.map(file => fs.readFileSync(path.join(directory, file), "utf8"));
    assert.ok(readings.every(data => !data.includes("fake-token")));
    const [first, second] = readings.map(data => JSON.parse(data)).sort((a, b) => a.slot.localeCompare(b.slot));
    assert.equal(first.slot, "0");
    assert.equal(second.slot, "1");
    assert.equal(first.profile, second.profile);
    assert.equal(first.account_hash, crypto.createHash("sha256").update("first@example.test").digest("hex"));
    assert.equal(second.account_hash, crypto.createHash("sha256").update("second@example.test").digest("hex"));
    assert.deepEqual(first.windows.map(w => w.ratio), [.72, .34]);
    assert.deepEqual(second.windows.map(w => w.ratio), [.25, .18]);
    await page.evaluate(() => { window.WIZ_global_data.oPEP7c = "second@example.test"; window.postMessage({type: "ai-quota-monitor-gemini-v1-refresh"}, location.origin); });
    await secondPage.evaluate(() => { window.WIZ_global_data.oPEP7c = "first@example.test"; window.postMessage({type: "ai-quota-monitor-gemini-v1-refresh"}, location.origin); });
    let swapped = false;
    for (let i = 0; i < 80; i++) {
      await page.waitForTimeout(250);
      const updated = files.map(file => JSON.parse(fs.readFileSync(path.join(directory, file), "utf8")));
      if (updated.find(r => r.account_hash === first.account_hash)?.slot === "1" && updated.find(r => r.account_hash === second.account_hash)?.slot === "0") { swapped = true; break; }
    }
    assert.ok(swapped, "account identity changed when Google account slots were reordered");
    assert.equal(fs.readdirSync(directory).filter(file => file.endsWith(".json")).length, 2);
    console.log("Browser extension → Windows native host → quota cache: passed");
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
