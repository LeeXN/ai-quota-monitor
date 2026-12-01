// Run against a disposable --no-browser instance using AQM_BASE_URL and AQM_PLAYWRIGHT.
const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const assert = require("node:assert/strict");
const fs = require("node:fs");

(async () => {
  const browser = await chromium.launch({executablePath: process.env.AQM_EDGE, headless: true});
  try {
    const page = await browser.newPage();
    await page.goto(process.env.AQM_BASE_URL);
    await page.getByRole("button", {name: "设置", exact: true}).click();
    const codex = page.locator(".source-row").filter({has: page.locator("summary", {hasText: "OpenAI GPT Codex"})}).first();
    await codex.locator("summary").first().click();
    await codex.getByRole("button", {name: "添加账号"}).click();
    const second = page.locator(".source-row").filter({has: page.locator("summary", {hasText: "OpenAI GPT Codex · 新账号"})});
    await second.getByLabel("手动 Token").fill("test-independent-token");
    await second.locator("details.advanced summary").click();
    await second.getByLabel("显示名称").fill("Codex 工作账号");
    await page.getByRole("button", {name: "保存并刷新"}).click();
    await page.waitForFunction(() => !document.querySelector("#settings-dialog").open);
    const settings = await (await page.request.get(`${process.env.AQM_BASE_URL}/api/settings`)).json();
    const clone = settings.providers.find(p => p.name === "Codex 工作账号");
    assert.ok(clone && clone.is_account && clone.has_token);
    assert.ok(!JSON.stringify(settings).includes("test-independent-token"));

    await page.getByRole("button", {name: "设置", exact: true}).click();
    const agy = page.locator(".source-row").filter({has: page.locator("summary", {hasText: "Google Antigravity"})}).first();
    await agy.locator("summary").first().click();
    await agy.getByRole("button", {name: "添加账号"}).click();
    const agyClone = page.locator(".source-row").filter({has: page.locator("summary", {hasText: "Google Antigravity · 新账号"})});
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await agyClone.locator("summary").first().click();
    await agyClone.getByRole("button", {name: "采集当前登录的 agy 账号"}).click({timeout: 25000});
    await page.waitForFunction(() => !document.querySelector("#save-settings").disabled, {timeout: 25000});
    const result = await (await page.request.get(`${process.env.AQM_BASE_URL}/api/settings`)).json();
    const agyAccount = result.providers.find(p => p.is_account && p.kind === "antigravity");
    assert.ok(agyAccount && agyAccount.agy_usage_file, "current agy account was not captured");
    assert.ok(fs.existsSync(agyAccount.agy_usage_file));
    page.once("dialog", dialog => dialog.accept());
    await agyClone.getByRole("button", {name: "删除此账号"}).click();
    await page.waitForFunction(async id => {
      const settings = await (await fetch("/api/settings")).json();
      return !settings.providers.some(provider => provider.id === id);
    }, agyAccount.id);
    assert.ok(!fs.existsSync(agyAccount.agy_usage_file), "unused managed snapshot was not removed");
    const final = await (await page.request.get(`${process.env.AQM_BASE_URL}/api/settings`)).json();
    assert.ok(final.providers.some(provider => provider.id === clone.id), "deleting AGY removed another source");
    console.log("Settings UI: isolated Codex account and live AGY capture and deletion passed");
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
