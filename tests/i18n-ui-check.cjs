// Run against a disposable local server and an isolated Edge session.
const {chromium} = require(process.env.AQM_PLAYWRIGHT);
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const net = require("node:net");
const http = require("node:http");
const {spawn} = require("node:child_process");
const {once} = require("node:events");

async function waitFor(fn, message) {
  for (let i = 0; i < 120; i++) {
    try { if (await fn()) return; } catch (_) { /* server is starting */ }
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error(message);
}

(async () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "aqm-i18n-"));
  const env = {...process.env, LOCALAPPDATA: path.join(root, "local")};
  const upstream = http.createServer((req, res) => {
    res.setHeader("Content-Type", "application/json");
    res.end('{"remaining":72}');
  });
  await new Promise(resolve => upstream.listen(0, "127.0.0.1", resolve));
  const config = path.join(root, "config.jsonc");
  fs.writeFileSync(config, JSON.stringify({providers: [
    {id:"gemini", name:"Google Gemini 桌面版", type:"gemini_desktop"},
    {id:"codex", name:"OpenAI GPT Codex", type:"openai_codex", enabled:false},
    {id:"agy", name:"Google Antigravity", type:"antigravity", enabled:false},
    {id:"custom", name:"我的自定义来源", type:"http_json", auth:{mode:"none"},
      http:{url:`http://127.0.0.1:${upstream.address().port}`, windows:[
        {id:"weekly", label:"每周额度", remaining_pct_path:"remaining"},
      ]}},
  ]}));
  const listener = net.createServer();
  await new Promise(resolve => listener.listen(0, "127.0.0.1", resolve));
  const address = `127.0.0.1:${listener.address().port}`;
  await new Promise(resolve => listener.close(resolve));
  const base = `http://${address}`;
  let app, browser;
  async function start() {
    app = spawn(process.env.AQM_EXE, ["--no-browser", "--config", config, "--listen", address],
      {env, windowsHide:true, stdio:"ignore"});
    await waitFor(async () => (await fetch(base + "/api/status")).ok, "app did not start");
  }
  async function stop() {
    if (app && app.exitCode === null && app.kill()) await once(app, "exit");
  }
  try {
    await start();
    browser = await chromium.launch({executablePath:process.env.AQM_EDGE, headless:true});
    const page = await browser.newPage();
    await page.goto(base);
    const button = name => page.getByRole("button", {name, exact:true});
    await page.locator("#board:not([hidden])").waitFor();
    assert.equal(await page.locator("html").getAttribute("lang"), "zh-CN");
    await button("设置").click();
    await button("通用").click();
    await page.locator('[name="language"]').selectOption("en");
    await button("取消").click();
    assert.equal((await (await page.request.get(base + "/api/settings")).json()).language, "zh-CN");

    await button("设置").click();
    await button("通用").click();
    await page.locator('[name="language"]').selectOption("en");
    await button("保存并刷新").click();
    await page.waitForFunction(() => !document.querySelector("#settings-dialog").open);
    await page.getByRole("heading", {name:"Subscription quotas"}).waitFor();
    assert.equal(await page.locator("html").getAttribute("lang"), "en");
    await page.getByRole("heading", {name:"Google Gemini Desktop"}).waitFor();
    await page.getByRole("heading", {name:"我的自定义来源"}).waitFor();
    await page.getByText("每周额度", {exact:true}).waitFor();
    assert.match(await page.locator("#quota-list").innerText(), /每周额度/);
    const bad = await page.request.put(base + "/api/settings", {data:{language:"fr"}});
    assert.equal(bad.status(), 400);
    assert.equal((await bad.json()).error, "Select a valid language");

    await button("Settings").click();
    await button("Sources").click();
    const gemini = page.locator(".source-row").filter({has:page.locator("summary",{hasText:"Google Gemini Desktop"})});
    await gemini.locator("summary").first().click();
    await gemini.getByRole("button",{name:"Install or update browser connector"}).waitFor();
    assert.equal(await gemini.getByLabel("Display name").inputValue(), "Google Gemini Desktop");
    const custom = page.locator(".source-row").filter({has:page.locator("summary",{hasText:"我的自定义来源"})});
    await custom.locator("summary").first().click();
    assert.equal(await custom.getByLabel("Display name").inputValue(), "我的自定义来源");
    const visibleChineseText = () => page.evaluate(() => {
      const result = [];
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      while (walker.nextNode()) {
        const text = walker.currentNode.nodeValue.trim();
        const parent = walker.currentNode.parentElement;
        if (/[\u4e00-\u9fff]/.test(text) && parent?.getClientRects().length &&
            !["我的自定义来源", "每周额度", "Language / 语言", "简体中文"].includes(text)) result.push(text);
      }
      return result;
    });
    assert.deepEqual(await visibleChineseText(), [], "English settings contain untranslated interface text");
    await button("Add source").click();
    await page.getByRole("heading",{name:"Add source"}).waitFor();
    await page.getByRole("button",{name:"Add quota field"}).waitFor();
    assert.deepEqual(await visibleChineseText(), [], "English quota editor contains untranslated interface text");
    await page.locator('#plan-form select[name="display_type"]').selectOption("balance");
    await page.getByRole("button",{name:"Add balance field"}).waitFor();
    assert.deepEqual(await visibleChineseText(), [], "English balance editor contains untranslated interface text");
    await page.locator("#cancel-plan").click();
    await button("General").click();
    await page.getByLabel("Low-quota threshold (%)").fill("15");
    await button("Save and refresh").click();
    await page.waitForFunction(() => !document.querySelector("#settings-dialog").open);
    const settings = JSON.parse(fs.readFileSync(config + ".settings.json", "utf8"));
    assert.equal(settings.language, "en");
    assert.equal(settings.providers?.custom?.name, undefined, "saving other settings rewrote the custom name");
    assert.equal(settings.providers?.gemini?.name, undefined, "display translation rewrote the built-in name");

    await stop();
    await start();
    await page.reload();
    await page.getByRole("heading", {name:"Subscription quotas"}).waitFor();
    assert.equal(await page.locator("html").getAttribute("lang"), "en");
    await button("Settings").click();
    await button("General").click();
    await page.locator('[name="language"]').selectOption("zh-CN");
    await button("Save and refresh").click();
    await page.getByRole("heading", {name:"订阅额度"}).waitFor();
    assert.equal((await (await page.request.get(base + "/api/settings")).json()).language, "zh-CN");
    console.log("Language UI: cancel, English, localized errors, custom data, restart, and Chinese passed");
  } finally {
    if (browser) await browser.close();
    await stop();
    await new Promise(resolve => upstream.close(resolve));
  }
})().catch(error => {console.error(error); process.exitCode = 1});
