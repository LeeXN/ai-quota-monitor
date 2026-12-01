// Disposable Edge profile: mocked Gemini responses, real extension + native host + Go collector.
const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const { execFileSync } = require("node:child_process");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

(async () => {
  const root = process.env.AQM_TEST_DIR;
  const extension = process.env.AQM_EXTENSION || path.resolve(__dirname, "../internal/bridge/extension");
  const local = path.join(root, "local");
  const browser = await chromium.launchPersistentContext(path.join(root, "profile"), {
    executablePath: process.env.AQM_EDGE, headless: true,
    args: [`--disable-extensions-except=${extension}`, `--load-extension=${extension}`],
    env: {...process.env, LOCALAPPDATA: local},
  });
  try {
    const worker = browser.serviceWorkers()[0] || await browser.waitForEvent("serviceworker", {timeout: 15000});
    await worker.evaluate(async () => {
      globalThis.fetch = async (url, options) => {
        const address = String(url);
        const slot = Number(address.match(/\/u\/(\d+)\//)?.[1]);
        if (slot > 1) return new Response("not signed in", {status: 404});
        if (address.includes("batchexecute")) {
          if (options.headers["X-Goog-AuthUser"] !== String(slot)) throw new Error("account header mismatch");
          const values = slot === 0 ? [.33, .07] : [.8, .2];
          const payload = [2, [[1000, values[0], 1, [[1900000000, 0]]], [2000, values[1], 2, [[1900600000, 0]]]]];
          return new Response(")]}'\n" + JSON.stringify([["wrb.fr", "jSf9Qc", JSON.stringify(payload)]]), {status: 200});
        }
        return new Response(JSON.stringify({oPEP7c: `user${slot}@example.com`, SNlM0e: `test-secret-${slot}`, cfb2h: "build"}), {status: 200});
      };
      discoveryRunning = false;
      await discoverAccounts();
    });
    const readDir = path.join(local, "ai-quota-monitor", "gemini-bridge", "readings");
    const profileDir = path.join(local, "ai-quota-monitor", "gemini-bridge", "profiles");
    for (let i = 0; i < 60; i++) {
      if (fs.existsSync(readDir) && fs.readdirSync(readDir).length === 2 && fs.existsSync(profileDir) && fs.readdirSync(profileDir).length === 1) break;
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    assert.equal(fs.readdirSync(readDir).length, 2);
    assert.equal(fs.readdirSync(profileDir).length, 1);
    const config = path.join(root, "config.jsonc");
    fs.writeFileSync(config, JSON.stringify({providers: [{id: "gemini", name: "Gemini", type: "gemini_desktop"}]}));
    const output = execFileSync(process.env.AQM_EXE, ["--json", "--config", config], {env: {...process.env, LOCALAPPDATA: local}, encoding: "utf8"});
    const snapshots = JSON.parse(output).sort((a, b) => a.account.localeCompare(b.account));
    assert.deepEqual(snapshots.map(s => s.account), ["user0@example.com", "user1@example.com"]);
    assert.deepEqual(snapshots.map(s => Math.round(s.windows[0].remaining_pct)), [67, 20]);
    assert.ok(snapshots.every(s => s.source_id === "gemini"));
    assert.ok(!JSON.stringify(snapshots).includes("test-secret"));
    assert.ok(browser.pages().every(page => !page.url().startsWith("https://gemini.google.com/")), "automatic discovery opened a Gemini tab");
    console.log("Automatic Gemini account discovery → native host → grouped remaining quotas: passed");
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
