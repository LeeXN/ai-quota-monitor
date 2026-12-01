const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const assert = require("node:assert/strict");

(async () => {
  const browser = await chromium.launch({executablePath: process.env.AQM_EDGE, headless: true});
  try {
    const page = await browser.newPage();
    await page.goto(process.env.AQM_BASE_URL);
    await page.locator("#board:not([hidden])").waitFor();
    const rows = page.locator("#quota-list .quota-row");
    assert.equal(await rows.count(), 4, "multiple Gemini accounts should be grouped under one source");
    const gemini = rows.filter({has: page.getByRole("heading", {name: "Google Gemini 桌面版"})});
    const selector = gemini.getByLabel("Google Gemini 桌面版账号");
    assert.equal(await selector.locator("option").count(), 2);
    assert.match(await gemini.innerText(), /76%/);
    await selector.selectOption("google-gemini-work");
    assert.match(await gemini.innerText(), /94%/);
    await gemini.getByRole("button", {name: "Google Gemini 桌面版详情"}).click();
    await page.getByText("账号：work@example.com").waitFor();
    assert.match(await page.locator("#details-body").innerText(), /94%/);
    await page.locator("#close-details").click();
    await page.goto(`${process.env.AQM_BASE_URL}/?source=google-gemini-work`);
    await page.getByText("账号：work@example.com").waitFor();
    console.log("Overview page: grouped sources, account switching, and detail links passed");
  } finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode = 1; });
