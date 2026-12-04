const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

async function check(locale) {
  const root = path.join(__dirname, "../internal/bridge/extension");
  const messages = JSON.parse(fs.readFileSync(path.join(root, "_locales", locale, "messages.json"), "utf8"));
  const elements = Object.fromEntries(["title", "description", "enable", "status"].map(id => [id, {
    textContent: "", addEventListener(_event, handler) { this.click = handler; },
  }]));
  let allowed = false;
  const chrome = {
    i18n: {getMessage: key => messages[key]?.message || "", getUILanguage: () => locale.replace("_", "-")},
    permissions: {contains: async () => allowed, request: async () => { allowed = true; return true; }},
    runtime: {sendMessage: async () => ({ok:true})},
  };
  const document = {documentElement:{lang:""}, getElementById: id => elements[id]};
  vm.runInNewContext(fs.readFileSync(path.join(root, "popup.js"), "utf8"), {chrome, document});
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(elements.title.textContent, messages.popupTitle.message);
  assert.equal(elements.description.textContent, messages.popupDescription.message);
  assert.equal(elements.enable.textContent, messages.enable.message);
  assert.equal(elements.status.textContent, messages.permissionRequired.message);
  await elements.enable.click();
  assert.equal(elements.enable.textContent, messages.reenable.message);
  assert.equal(elements.status.textContent, messages.enabled.message);
}

Promise.all([check("en"), check("zh_CN")])
  .then(() => console.log("Connector popup: English and Chinese permission states passed"))
  .catch(error => {console.error(error); process.exitCode = 1});
