importScripts("discovery.js");
const eventName = "ai-quota-monitor-gemini-v1";
const nativeHost = "local.ai_quota_monitor.gemini";
const agyHosts = ["https://antigravity.google.com/*", "https://antigravity.static.usercontent.goog/*"];
const agyScriptID = "antigravity-quota-v1";
let port;
let profilePromise;
function getProfile() {
  profilePromise ||= (async () => {
    let {profile} = await chrome.storage.local.get("profile");
    if (!profile) {
      profile = crypto.randomUUID().replaceAll("-", "");
      await chrome.storage.local.set({profile});
    }
    return profile;
  })();
  return profilePromise;
}
async function send(message, sender) {
  if (message?.type !== eventName || sender.frameId !== 0 || !sender.url?.startsWith("https://gemini.google.com/")) return;
  const url = new URL(sender.url);
  const slot = (url.pathname.match(/^\/u\/(\d+)(?:\/|$)/) || [])[1] || "0";
  if (message.slot !== slot || !Array.isArray(message.windows)) return;
  const profile = await getProfile();
  sendNative({version: 1, profile, slot, account_hash: message.account_hash, account_email: message.account_email, tier: message.tier, windows: message.windows, observed_at: Math.floor(Date.now() / 1000)});
}
function sendNative(message) {
  try {
    if (!port) {
      port = chrome.runtime.connectNative(nativeHost);
      port.onDisconnect.addListener(() => { void chrome.runtime.lastError; port = null; });
      port.onMessage.addListener(() => {});
    }
    port.postMessage(message);
  } catch (_) { port = null; }
}
let discoveryRunning = false;
async function discoverAccounts() {
  if (discoveryRunning) return;
  discoveryRunning = true;
  try { await AIQuotaDiscovery.run({fetchFn: fetch, profile: await getProfile(), send: sendNative}); }
  finally { discoveryRunning = false; }
}
async function sendAntigravity(message, sender) {
  if (message?.type !== "ai-quota-monitor-antigravity-v1" || !sender.tab?.url || !sender.url || !Array.isArray(message.windows)) return;
  if (!await chrome.permissions.contains({origins: agyHosts})) return;
  let top, frame;
  try { top = new URL(sender.tab.url); frame = new URL(sender.url); } catch (_) { return; }
  if (top.protocol !== "https:" || top.hostname !== "antigravity.google.com" || frame.protocol !== "https:" || !["antigravity.google.com", "antigravity.static.usercontent.goog"].includes(frame.hostname)) return;
  const slot = (top.pathname.match(/^\/u\/(\d+)(?:\/|$)/) || [])[1] || "0";
  const profile = await getProfile();
  sendNative({type: "antigravity", version: 1, profile, slot, account_email: message.account_email || "", account_hash: message.account_hash || "", plan: message.plan || "", windows: message.windows, observed_at: message.observed_at});
}
let agyRegisterPromise;
function registerAntigravity() {
  if (!agyRegisterPromise) {
    agyRegisterPromise = registerAntigravityOnce().finally(() => { agyRegisterPromise = null; });
  }
  return agyRegisterPromise;
}
async function registerAntigravityOnce() {
  const allowed = await chrome.permissions.contains({origins: agyHosts});
  if (!allowed) return false;
  const current = await chrome.scripting.getRegisteredContentScripts({ids: [agyScriptID]});
  const spec = {id: agyScriptID, matches: agyHosts, js: ["agy-parser.js", "agy-content.js"], allFrames: true, runAt: "document_idle", persistAcrossSessions: true};
  if (current.length) await chrome.scripting.updateContentScripts([spec]);
  else await chrome.scripting.registerContentScripts([spec]);
  const tabs = await chrome.tabs.query({url: "https://antigravity.google.com/*"});
  await Promise.all(tabs.filter(tab => tab.id != null && !tab.discarded).map(tab =>
    chrome.scripting.executeScript({target: {tabId: tab.id, allFrames: true}, files: ["agy-parser.js", "agy-content.js"]}).catch(() => {})
  ));
  return true;
}
chrome.runtime.onMessage.addListener((message, sender, reply) => {
  if (message?.type === "ai-quota-monitor-antigravity-v1") void sendAntigravity(message, sender);
  else if (message?.type === "enable-antigravity") {
    registerAntigravity().then(ok => reply({ok})).catch(() => reply({ok: false}));
    return true;
  } else void send(message, sender);
});
async function refreshTabs() {
  const tabs = await chrome.tabs.query({url: "https://gemini.google.com/*"});
  for (const tab of tabs) if (tab.id != null && !tab.discarded) {
    chrome.tabs.sendMessage(tab.id, {type: `${eventName}-refresh`}, () => void chrome.runtime.lastError);
  }
}
async function checkConnector() {
  const version = chrome.runtime.getManifest().version;
  const reply = await chrome.runtime.sendNativeMessage(nativeHost, {
    type: "connector-check", version, profile: await getProfile(),
  });
  if (!/^\d{1,5}(?:\.\d{1,5}){0,3}$/.test(reply?.version || "")) return;
  const current = version.split(".").map(Number);
  const next = reply.version.split(".").map(Number);
  const delta = Array.from({length: 4}, (_, i) => (next[i] || 0) - (current[i] || 0)).find(n => n !== 0);
  if (!(delta > 0)) return;
  // A user may have loaded a copy from a different folder. Avoid reload loops.
  const attempt = await chrome.storage.local.get("reloadAttempt");
  if (attempt.reloadAttempt === reply.version) return;
  await chrome.storage.local.set({reloadAttempt: reply.version});
  chrome.runtime.reload();
}
chrome.alarms.create("connector-version", {periodInMinutes: 1});
chrome.alarms.onAlarm.addListener(alarm => {
  if (alarm.name === "connector-version") void checkConnector().catch(() => {});
});
void checkConnector().catch(() => {});
chrome.alarms.create("refresh", {periodInMinutes: 2});
chrome.alarms.create("discover", {periodInMinutes: 5});
chrome.alarms.onAlarm.addListener(alarm => { if (alarm.name === "refresh") void refreshTabs(); if (alarm.name === "discover") void discoverAccounts(); });
chrome.runtime.onStartup.addListener(() => { void refreshTabs(); void discoverAccounts(); void registerAntigravity().catch(() => {}); });
chrome.runtime.onInstalled.addListener(() => { void discoverAccounts(); void registerAntigravity().catch(() => {}); });
void discoverAccounts();
