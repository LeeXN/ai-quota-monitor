// Headed Windows Edge, disposable profile, real app form and native messaging.
const {chromium} = require(process.env.AQM_PLAYWRIGHT);
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const {spawn} = require("node:child_process");
const {once} = require("node:events");
const net = require("node:net");

(async () => {
  const root = process.env.AQM_TEST_DIR;
  const env = {...process.env, LOCALAPPDATA:path.join(root,"local")};
  const config = path.join(root,"config.jsonc");
  fs.writeFileSync(config, JSON.stringify({providers:[{id:"gemini",name:"Gemini",type:"gemini_desktop"}]}));
  const listener = net.createServer();
  await new Promise(resolve => listener.listen(0,"127.0.0.1",resolve));
  const address = "127.0.0.1:" + listener.address().port;
  await new Promise(resolve => listener.close(resolve));
  const server = spawn(env.AQM_EXE,["--no-browser","--config",config,"--listen",address],{env,windowsHide:true});
  const url = "http://" + address;
  let browser, dashboard;
  try {
    dashboard = await chromium.launch({executablePath:env.AQM_EDGE,headless:false});
    const page = await dashboard.newPage();
    await page.goto(url);
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await page.locator(".source-row summary").first().click();
    const controls = page.locator(".bridge-instructions");
    const install = controls.getByRole("button",{name:"安装或更新浏览器连接器"});
    await install.click();
    await controls.locator("code").waitFor();
    assert.match(await controls.getByRole("status").innerText(),/尚未收到/);
    const extension = await controls.locator("code").innerText();
    for (const locale of ["en", "zh_CN"]) {
      assert.ok(fs.existsSync(path.join(extension, "_locales", locale, "messages.json")),
        `installed connector is missing ${locale} translations`);
    }
    const manifestPath = path.join(extension,"manifest.json");
    const manifest = JSON.parse(fs.readFileSync(manifestPath));
    assert.equal(manifest.version,env.AQM_NEW_VERSION);
    manifest.version = env.AQM_OLD_VERSION;
    fs.writeFileSync(manifestPath,JSON.stringify(manifest));
    fs.writeFileSync(path.join(extension,"..","installed-version"),manifest.version);
    browser = await chromium.launchPersistentContext(path.join(root,"profile"),{
      executablePath:env.AQM_EDGE,headless:false,env,
      args:[`--disable-extensions-except=${extension}`,`--load-extension=${extension}`],
    });
    const worker = browser.serviceWorkers()[0] || await browser.waitForEvent("serviceworker");
    assert.equal(await worker.evaluate(() => chrome.runtime.getManifest().version),env.AQM_OLD_VERSION);
    await page.waitForFunction(async () => (await (await fetch("/api/bridge")).json()).connector.older === 1);
    const profile = await worker.evaluate(async () => (await chrome.storage.local.get("profile")).profile);
    await page.getByRole("button",{name:"取消",exact:true}).click();
    await page.getByRole("button",{name:"设置",exact:true}).click();
    await page.locator(".source-row summary").first().click();
    await install.click();
    // The running worker must notice the update on its own periodic alarm.
    await controls.getByText(new RegExp("确认运行 v" + env.AQM_NEW_VERSION)).waitFor({timeout:100000});
    const updated = browser.serviceWorkers().find(w => w.url() === worker.url());
    assert.ok(updated);
    assert.equal(await updated.evaluate(() => chrome.runtime.getManifest().version),env.AQM_NEW_VERSION);
    assert.equal(await updated.evaluate(async () => (await chrome.storage.local.get("profile")).profile),profile);
    console.log("Windows installer button, first install pending, old-version acknowledgement, automatic reload and preserved browser profile passed.");
  } finally {
    if (browser) await browser.close();
    if (dashboard) await dashboard.close();
    if (server.exitCode === null && server.kill()) await once(server,"exit");
  }
})().catch(err => {console.error(err); process.exitCode = 1});
