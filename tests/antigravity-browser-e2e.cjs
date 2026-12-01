// Synthetic pages and a disposable browser profile; never reads user sessions.
const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const { execFileSync, spawn } = require("node:child_process");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const net = require("node:net");
const { once } = require("node:events");

const root = process.env.AQM_TEST_DIR, local = path.join(root, "local");
const email = index => `agy${index}@example.test`;
async function waitFor(fn, message) {
  for (let i=0; i<120; i++) {
    try { const value = await fn(); if (value) return value; } catch (_) { /* server is starting */ }
    await new Promise(resolve=>setTimeout(resolve,100));
  }
  throw new Error(message);
}
const html = index => `<!doctype html><html><body>
<div aria-label="Google Account: Test (${email(index)})"></div>
<div role="dialog"><h2>Models &amp; Usage</h2>
<p>Your plan: Google AI Pro</p><h3>Gemini Models</h3>
<div>Weekly Limit Remaining</div><div>${index ? 30 : 100}%</div>
<div>Five Hour Limit Remaining</div><div>${index ? 55 : 100}%</div>
<h3>Claude and GPT models</h3><div>Weekly Limit Remaining</div>
<p>You have hit your weekly limit, it refreshes in 3 days, 20 hours.</p><div>0%</div>
<div>Five Hour Limit Remaining</div><p>The 5-hour limit does not currently apply.</p>
</div><input type="hidden" value="test-secret-must-not-be-saved"></body></html>`;

(async () => {
  let server;
  const browser = await chromium.launchPersistentContext(path.join(root, "profile"), {
    executablePath:process.env.AQM_EDGE, headless:true,
    args:[`--disable-extensions-except=${process.env.AQM_EXTENSION}`,`--load-extension=${process.env.AQM_EXTENSION}`],
    env:{...process.env, LOCALAPPDATA:local},
  });
  try {
    await browser.route("https://antigravity.google.com/**", async route => {
      const url = new URL(route.request().url());
      const content = url.pathname.startsWith("/u/1/")
        ? '<!doctype html><iframe src="https://antigravity.static.usercontent.goog/web/test"></iframe>'
        : html(0);
      await route.fulfill({status:200, contentType:"text/html", body:content});
    });
    await browser.route("https://antigravity.static.usercontent.goog/**", route => route.fulfill({status:200, contentType:"text/html", body:html(1)}));
    const worker = browser.serviceWorkers()[0] || await browser.waitForEvent("serviceworker", {timeout:15000});
    assert.equal(await worker.evaluate(() => registerAntigravity()), true);
    const first = await browser.newPage();
    await first.goto("https://antigravity.google.com/remote");
    const second = await browser.newPage();
    await second.goto("https://antigravity.google.com/u/1/remote");
    const dir = path.join(local,"ai-quota-monitor","gemini-bridge","antigravity-readings");
    for (let i=0; i<120; i++) {
      if (fs.existsSync(dir) && fs.readdirSync(dir).filter(name=>name.endsWith(".json")).length === 2) break;
      await new Promise(resolve=>setTimeout(resolve,100));
    }
    const files = fs.readdirSync(dir).filter(name=>name.endsWith(".json"));
    assert.equal(files.length,2,"two accounts were not independently synced");
    const readings = files.map(name=>JSON.parse(fs.readFileSync(path.join(dir,name),"utf8"))).sort((a,b)=>a.slot.localeCompare(b.slot));
    assert.deepEqual(readings.map(item=>item.account_email),[email(0),email(1)]);
    assert.deepEqual(readings.map(item=>item.windows[0].remaining_pct),[100,30]);
    assert.ok(readings.every(item=>item.windows[2].remaining_pct === 0 && item.windows[3].not_applicable));
    assert.ok(!JSON.stringify(readings).includes("test-secret"));
    const config = path.join(root,"config.jsonc");
    fs.writeFileSync(config,JSON.stringify({providers:[{id:"agy",name:"Antigravity",type:"antigravity"}]}));
    const output = execFileSync(process.env.AQM_EXE,["--json","--config",config],{
      env:{...process.env,LOCALAPPDATA:local,USERPROFILE:root,PATH:root},encoding:"utf8",windowsHide:true,
    });
    const snapshots = JSON.parse(output).filter(item=>item.endpoint === "browser:antigravity").sort((a,b)=>a.account.localeCompare(b.account));
    assert.deepEqual(snapshots.map(item=>item.account),[email(0),email(1)]);
    assert.deepEqual(snapshots.map(item=>item.windows[0].remaining_pct),[100,30]);
    assert.ok(snapshots.every(item=>item.windows.length === 3 && item.extras[0].value === "暂不适用"));
    const listener = net.createServer();
    await new Promise(resolve=>listener.listen(0,"127.0.0.1",resolve));
    const port=listener.address().port;
    await new Promise(resolve=>listener.close(resolve));
    const base=`http://127.0.0.1:${port}`;
    server=spawn(process.env.AQM_EXE,["--no-browser","--config",config,"--listen",`127.0.0.1:${port}`],{
      env:{...process.env,LOCALAPPDATA:local,USERPROFILE:root,PATH:root},windowsHide:true,stdio:"ignore",
    });
    await waitFor(async()=> (await fetch(`${base}/api/status`)).ok,"server did not start");
    const page=await browser.newPage();
    await page.goto(base);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    const source=page.locator(".source-row").filter({has:page.locator("summary",{hasText:"Antigravity"})}).first();
    await source.locator("summary").first().click();
    await source.getByRole("checkbox",{name:`监控 ${email(1)}`}).uncheck();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await waitFor(async()=>{
      const settings=await (await page.request.get(`${base}/api/settings`)).json();
      return settings.providers[0]?.hidden_bridge_accounts?.length === 1;
    },"deletion did not persist");
    await waitFor(async()=>{
      const status=await (await page.request.get(`${base}/api/status`)).json();
      return !status.refreshing && status.snapshots.some(s=>s.account===email(0)) && !status.snapshots.some(s=>s.account===email(1));
    },"deleted browser account remained in overview");
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await source.locator("summary").first().click();
    await source.getByRole("checkbox",{name:`监控 ${email(1)}`}).check();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await waitFor(async()=>{
      const status=await (await page.request.get(`${base}/api/status`)).json();
      return !status.refreshing && status.snapshots.some(s=>s.account===email(0)) && status.snapshots.some(s=>s.account===email(1));
    },"restored browser account did not return");
    console.log("Antigravity browser → native bridge → two isolated accounts and UI deletion/restore: passed (top frame and iframe)");
  } finally {
    if (server && server.exitCode===null) { server.kill(); await once(server,"exit"); }
    await browser.close();
  }
})().catch(error=>{console.error(error);process.exitCode=1});
