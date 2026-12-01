// Read account-specific Gemini usage pages using the browser's own session.
// Only the account address, its stable hash, and quota numbers leave the browser.
(() => {
  function field(html, name) {
    const match = html.match(new RegExp(`"${name}"\\s*:\\s*"((?:\\\\.|[^"\\\\])*)"`));
    if (!match) return "";
    try { return JSON.parse(`"${match[1]}"`); } catch (_) { return ""; }
  }
  function emailFrom(html) {
    const email = field(html, "oPEP7c").trim().toLowerCase();
    return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) && email.length <= 254 ? email : "";
  }
  function parseUsage(text) {
    for (const line of text.split("\n")) {
      if (!line.includes("jSf9Qc")) continue;
      try {
        const envelope = JSON.parse(line);
        const frame = Array.isArray(envelope) && envelope.find(row => Array.isArray(row) && row[1] === "jSf9Qc");
        if (!frame || typeof frame[2] !== "string") continue;
        const payload = JSON.parse(frame[2]);
        const windows = (Array.isArray(payload?.[1]) ? payload[1] : [])
          .filter(row => Array.isArray(row) && (row[2] === 1 || row[2] === 2))
          .map(row => ({kind: row[2], ratio: row[1], reset: row[3]?.[0]?.[0] || 0}));
        if (!windows.length || windows.some(w => !Number.isFinite(w.ratio) || w.ratio < 0 || w.ratio > 1.5)) continue;
        return {tier: Number.isInteger(payload[0]) ? payload[0] : 0, windows};
      } catch (_) { /* Continue to another RPC frame. */ }
    }
    return null;
  }
  async function hashEmail(email) {
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(email));
    return [...new Uint8Array(digest)].map(b => b.toString(16).padStart(2, "0")).join("");
  }
  async function run({fetchFn, profile, send}) {
    const seen = new Set();
    const accounts = [];
    let misses = 0;
    // Google maps signed-in browser accounts to /u/N/. Two absent/duplicate
    // slots terminate the scan; no tabs are opened and no login state is changed.
    for (let index = 0; index < 20 && misses < 2; index++) {
      const slot = String(index);
      let foundAccount = false;
      try {
        const prefix = `/u/${slot}`;
        const response = await fetchFn(`https://gemini.google.com${prefix}/usage`, {credentials: "include", cache: "no-store", signal: AbortSignal.timeout(10000)});
        if (!response.ok || (response.url && new URL(response.url).hostname !== "gemini.google.com")) { misses++; continue; }
        const html = await response.text();
        const email = emailFrom(html);
        if (!email || seen.has(email)) { misses++; continue; }
        foundAccount = true;
        seen.add(email); misses = 0;
        const hash = await hashEmail(email);
        accounts.push({slot, email, account_hash: hash});
        const token = field(html, "SNlM0e");
        if (!token) continue;
        const bl = field(html, "cfb2h");
        const query = new URLSearchParams({rpcids: "jSf9Qc", "source-path": `${prefix}/usage`, hl: "en", rt: "c"});
        if (bl) query.set("bl", bl);
        const body = new URLSearchParams({"f.req": '[[["jSf9Qc","[]",null,"generic"]]]', at: token});
        const quota = await fetchFn(`https://gemini.google.com${prefix}/_/BardChatUi/data/batchexecute?${query}`, {
          method: "POST", credentials: "include", headers: {"X-Goog-AuthUser": slot}, body, signal: AbortSignal.timeout(10000),
        });
        if (!quota.ok) continue;
        const data = parseUsage(await quota.text());
        if (data) send({version: 1, profile, slot, account_hash: hash, account_email: email, ...data, observed_at: Math.floor(Date.now() / 1000)});
      } catch (_) { if (!foundAccount) misses++; }
    }
    // Do not erase a previous account list on a network or temporary login error.
    if (accounts.length) send({type: "accounts", version: 1, profile, accounts, observed_at: Math.floor(Date.now() / 1000)});
    return accounts;
  }
  globalThis.AIQuotaDiscovery = Object.freeze({run, field, emailFrom, parseUsage});
})();
