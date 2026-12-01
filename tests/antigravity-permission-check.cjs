const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

let allowed = false, registrations = 0, registered = false, onMessage;
const sent = [];
const event = {addListener() {}};
const chrome = {
  storage:{local:{async get(){return {profile:"a".repeat(32)}},async set(){}}},
  permissions:{async contains(){return allowed}},
  scripting:{
    async getRegisteredContentScripts(){return registered ? [{id:"antigravity-quota-v1"}] : []},
    async registerContentScripts(){registrations++; await Promise.resolve(); registered = true},
    async updateContentScripts(){}, async executeScript(){},
  },
  tabs:{async query(){return []}},
  alarms:{create(){},onAlarm:event},
  runtime:{onMessage:{addListener(fn){onMessage=fn}},onStartup:event,onInstalled:event,
    connectNative(){return {onDisconnect:event,onMessage:event,postMessage(message){sent.push(message)}}}},
};
const context = vm.createContext({chrome, URL, Promise, crypto:require("node:crypto").webcrypto,
  importScripts(){}, AIQuotaDiscovery:{async run(){}}, fetch:async()=>({})});
vm.runInContext(fs.readFileSync(path.join(__dirname,"../internal/bridge/extension/background.js"),"utf8"),context);
(async()=>{
  assert.equal(await vm.runInContext("registerAntigravity()",context),false);
  assert.equal(registrations,0,"registered without optional site permission");
  allowed=true;
  const result = await vm.runInContext("Promise.all([registerAntigravity(), registerAntigravity()])",context);
  assert.deepEqual(Array.from(result),[true,true]);
  assert.equal(registrations,1,"concurrent activation registered twice");
  const message={type:"ai-quota-monitor-antigravity-v1",windows:[],observed_at:Math.floor(Date.now()/1000)};
  const sender={tab:{url:"https://antigravity.google.com/u/1/remote"},url:"https://antigravity.static.usercontent.goog/frame"};
  onMessage(message,sender,()=>{});
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sent.length,1);
  assert.equal(sent[0].slot,"1");
  allowed=false;
  onMessage(message,sender,()=>{});
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sent.length,1,"continued reading after site permission was revoked");
  console.log("Antigravity optional permission: denied, concurrent enable, and revoke passed");
})().catch(error=>{console.error(error);process.exitCode=1});
