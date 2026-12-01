const assert = require("node:assert/strict");
const crypto = require("node:crypto");
globalThis.crypto ||= crypto.webcrypto;
require("../internal/bridge/extension/discovery.js");

(async () => {
  const calls = [];
  const messages = [];
  const fetchFn = async (url, options) => {
    calls.push({url, options});
    const slot = Number(url.match(/\/u\/(\d+)\//)[1]);
    if (url.includes("batchexecute")) {
      assert.equal(options.headers["X-Goog-AuthUser"], String(slot));
      if (slot === 1) return {ok: false}; // Account exists even when it has no usage entitlement.
      const inner = [2, [[2400, .33, 1, [[1900000000, 0]]], [3000, .07, 2, [[1900600000, 0]]]]];
      return {ok: true, text: async () => ")]}'\n" + JSON.stringify([["wrb.fr", "jSf9Qc", JSON.stringify(inner)]])};
    }
    if (slot > 1) return {ok: false, url};
    return {ok: true, url, text: async () => JSON.stringify({oPEP7c: `user${slot}@example.com`, SNlM0e: `fake-token-${slot}`, cfb2h: "build"})};
  };
  const accounts = await AIQuotaDiscovery.run({fetchFn, profile: "a".repeat(32), send: value => messages.push(value)});
  assert.deepEqual(accounts.map(a => a.email), ["user0@example.com", "user1@example.com"]);
  assert.equal(calls.filter(c => c.url.includes("batchexecute")).length, 2);
  assert.equal(messages.filter(m => m.type === "accounts")[0].accounts.length, 2);
  assert.deepEqual(messages.filter(m => !m.type)[0].windows.map(w => w.ratio), [.33, .07]);
  assert.ok(!JSON.stringify(messages).includes("fake-token"));
  console.log("Gemini automatic discovery: two accounts, isolated quota and missing entitlement passed");
})().catch(error => { console.error(error); process.exitCode = 1; });
