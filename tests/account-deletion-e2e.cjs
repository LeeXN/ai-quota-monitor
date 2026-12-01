// End-to-end deletion checks using synthetic accounts and a disposable config.
const { chromium } = require(process.env.AQM_PLAYWRIGHT);
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const http = require("node:http");
const net = require("node:net");
const { spawn, spawnSync } = require("node:child_process");
const { once } = require("node:events");

const root = process.env.AQM_TEST_DIR;
const exe = process.env.AQM_EXE;
const local = path.join(root, "local");
const env = {...process.env, LOCALAPPDATA: local};
const profile = "a".repeat(32);
const now = () => Math.floor(Date.now() / 1000);
const hash = email => crypto.createHash("sha256").update(email).digest("hex");
const account = (slot, email) => ({slot, email, account_hash: hash(email)});
const alice = account("0", "alice@example.test");
const bob = account("1", "bob@example.test");
const accountID = item => `${profile}-a${item.account_hash}`;

function nativePush() {
  const discovery = {type:"accounts", version:1, profile, accounts:[alice,bob], observed_at:now()};
  const messages = [discovery, ...[alice,bob].map((item, i) => ({version:1, profile, slot:item.slot,
    account_email:item.email, account_hash:item.account_hash, windows:[{kind:1,ratio:i ? .3 : .1,reset:0}], observed_at:now()}))];
  const input = Buffer.concat(messages.map(message => {
    const json = Buffer.from(JSON.stringify(message));
    const size = Buffer.alloc(4); size.writeUInt32LE(json.length); return Buffer.concat([size,json]);
  }));
  const result = spawnSync(exe, ["--native-bridge"], {env, input, windowsHide:true});
  assert.equal(result.status, 0, "native bridge failed");
}
async function freePort() {
  const listener = net.createServer();
  await new Promise(resolve => listener.listen(0, "127.0.0.1", resolve));
  const port = listener.address().port;
  await new Promise(resolve => listener.close(resolve));
  return port;
}
async function waitFor(fn, message) {
  let last;
  for (let i=0; i<120; i++) {
    try { last = await fn(); if (last) return last; } catch (_) { /* server still starting */ }
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error(`${message}; last=${JSON.stringify(last)}`);
}

(async () => {
  fs.mkdirSync(root, {recursive:true});
  nativePush();
  const upstream = http.createServer((req, res) => {
    if (!["Bearer base-token", "Bearer secondary-token"].includes(req.headers.authorization)) { res.writeHead(401).end(); return; }
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify({rate_limit:{primary_window:{used_percent:req.headers.authorization.includes("secondary") ? 60 : 20}}}));
  });
  await new Promise(resolve => upstream.listen(0, "127.0.0.1", resolve));
  const externalCred = path.join(root, "other-codex-auth.json");
  fs.writeFileSync(externalCred, JSON.stringify({tokens:{access_token:"secondary-token"}}));
  const config = path.join(root, "config.jsonc");
  fs.writeFileSync(config, JSON.stringify({refresh_interval_sec:120,providers:[
    {id:"gemini", name:"Gemini", type:"gemini_desktop", bridge_account:accountID(alice)},
    {id:"codex", name:"Codex", type:"openai_codex", endpoint:`http://127.0.0.1:${upstream.address().port}/usage`, auth:{token:"base-token"}},
  ]}));
  let child, browser;
  try {
    async function start() {
      const port = await freePort();
      const url = `http://127.0.0.1:${port}`;
      child = spawn(exe,["--no-browser","--config",config,"--listen",`127.0.0.1:${port}`],{env,windowsHide:true,stdio:"ignore"});
      await waitFor(async () => (await fetch(`${url}/api/status`)).ok, "application did not start");
      return url;
    }
    async function stop() { if (child && child.exitCode === null) { child.kill(); await once(child,"exit"); } }
    let base = await start();
    browser = await chromium.launch({executablePath:process.env.AQM_EDGE,headless:process.env.AQM_HEADED !== "1"});
    const page = await browser.newPage();
    async function snapshots(expected) {
      return waitFor(async () => {
        const data=await (await page.request.get(`${base}/api/status`)).json();
        if (data.refreshing || data.snapshots?.length !== expected) return false;
        return data.snapshots;
      },`expected ${expected} ready snapshots`);
    }
    await page.goto(base); await snapshots(3);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    const sourceRow = name => page.locator(".source-row").filter({has:page.locator("summary",{hasText:name})}).first();
    let gemini = sourceRow("Gemini"); await gemini.locator("summary").first().click();
    await gemini.getByRole("button",{name:"添加账号"}).click();
    let added = sourceRow("Gemini · 新账号");
    await added.getByLabel("Gemini 账号").selectOption(accountID(bob));
    await page.getByRole("button",{name:"取消",exact:true}).click();
    const beforeSave = await (await page.request.get(`${base}/api/settings`)).json();
    assert.equal(beforeSave.providers.length,2,"cancel left a blank account behind");
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    await gemini.getByRole("button",{name:"添加账号"}).click();
    await added.getByLabel("Gemini 账号").selectOption(accountID(bob));
    await added.getByLabel("显示名称").fill("Gemini 工作账号");
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await snapshots(3); // pinned Alice + explicitly bound Bob + Codex, no automatic duplicate

    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).uncheck();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await snapshots(2);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).check();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    assert.equal((await snapshots(3)).find(s=>s.account===bob.email).name,"Gemini 工作账号");
    await page.getByRole("button",{name:"设置",exact:true}).click();
    added=sourceRow("Gemini 工作账号"); await added.locator("summary").first().click();
    page.once("dialog", dialog=>dialog.dismiss());
    await added.getByRole("button",{name:"删除此账号"}).click();
    assert.equal(await sourceRow("Gemini 工作账号").count(),1,"cancel changed settings");
    page.once("dialog", dialog=>dialog.accept());
    await added.getByRole("button",{name:"删除此账号"}).click();
    await waitFor(async()=>{const x=await (await page.request.get(`${base}/api/settings`)).json();return !x.providers.some(p=>p.name==="Gemini 工作账号")},"manual Gemini account was not removed");
    await page.getByRole("button",{name:"关闭设置"}).click();
    let current=await snapshots(2);
    assert.deepEqual(current.filter(s=>s.type==="gemini_desktop").map(s=>s.account),[alice.email]);
    nativePush();
    await page.request.post(`${base}/api/refresh`);
    current=await snapshots(2);
    assert.ok(!current.some(s=>s.account===bob.email),"deleted Gemini account was rediscovered");

    // A removed account is still recoverable from the discovered-account list.
    await page.getByRole("button",{name:"设置",exact:true}).click();
    gemini=sourceRow("Gemini"); await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).check();
    await page.getByRole("button",{name:"取消",exact:true}).click();
    await snapshots(2);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    assert.equal(await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).isChecked(),false);
    await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).check();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    current=await snapshots(3);
    assert.deepEqual(current.filter(s=>s.type==="gemini_desktop").map(s=>s.account).sort(),[alice.email,bob.email]);

    // Deleting the pinned/default account hides it even when it stays logged in.
    await page.getByRole("button",{name:"设置",exact:true}).click();
    gemini=sourceRow("Gemini"); await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${alice.email}`}).uncheck();
    await page.keyboard.press("Escape");
    await snapshots(3);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${alice.email}`}).uncheck();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    current=await snapshots(2);
    assert.deepEqual(current.filter(s=>s.type==="gemini_desktop").map(s=>s.account),[bob.email]);

    // Non-Gemini deletion must remove settings but keep the user's credential file.
    await page.getByRole("button",{name:"设置",exact:true}).click();
    let codex=sourceRow("Codex"); await codex.locator("summary").first().click();
    await codex.getByRole("button",{name:"添加账号"}).click();
    let codexExtra=sourceRow("Codex · 新账号");
    await codexExtra.getByLabel("凭证文件").fill(externalCred);
    await codexExtra.locator("details.advanced summary").click();
    await codexExtra.getByLabel("显示名称").fill("Codex 工作账号");
    await page.getByRole("button",{name:"保存并刷新"}).click(); await snapshots(3);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    codexExtra=sourceRow("Codex 工作账号"); await codexExtra.locator("summary").first().click();
    await codexExtra.locator("details.advanced summary").click();
    await codexExtra.getByLabel("显示名称").fill("未保存的修改");
    await codexExtra.getByRole("button",{name:"删除此账号"}).click();
    assert.match(await page.locator("#settings-error").innerText(),/先保存或取消/);
    await codexExtra.getByLabel("显示名称").fill("Codex 工作账号");
    page.once("dialog", dialog=>dialog.accept());
    await codexExtra.getByRole("button",{name:"删除此账号"}).click();
    await waitFor(async()=>{const x=await (await page.request.get(`${base}/api/settings`)).json();return !x.providers.some(p=>p.name==="Codex 工作账号")},"Codex account was not removed");
    await page.getByRole("button",{name:"关闭设置"}).click(); await snapshots(2);
    assert.equal(JSON.parse(fs.readFileSync(externalCred,"utf8")).tokens.access_token,"secondary-token");

    await stop(); base=await start();
    await page.goto(base); current=await snapshots(2);
    assert.deepEqual(current.filter(s=>s.type==="gemini_desktop").map(s=>s.account),[bob.email]);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    gemini=sourceRow("Gemini"); await gemini.locator("summary").first().click();
    await gemini.getByRole("checkbox",{name:`监控 ${bob.email}`}).uncheck();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    await snapshots(1); // all Gemini accounts hidden
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await gemini.locator("summary").first().click();
    await gemini.getByRole("button",{name:"监控全部账号"}).click();
    await page.getByRole("button",{name:"保存并刷新"}).click();
    const restored=await snapshots(3);
    assert.deepEqual(restored.filter(s=>s.type==="gemini_desktop").map(s=>s.windows[0].remaining_pct).sort(),[70,90]);
    assert.equal(restored.find(s=>s.account===alice.email).id,"gemini","original pinned binding was lost");
    console.log("Account deletion UI: cancel, remove, immediate refresh, rediscovery, restart, restore, and credential preservation passed");
    await stop();
  } finally {
    if (child && child.exitCode === null) child.kill();
    if (browser) await browser.close();
    await new Promise(resolve=>upstream.close(resolve));
  }
})().catch(error=>{console.error(error);process.exitCode=1});
