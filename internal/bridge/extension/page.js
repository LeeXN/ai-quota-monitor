// Gemini's undocumented quota response format was informed by AI Quota Deck.
// See THIRD_PARTY_NOTICES.md for its MIT licence. Login data stays in the tab.
(() => {
  const eventName = "ai-quota-monitor-gemini-v1";
  const slot = (location.pathname.match(/^\/u\/(\d+)(?:\/|$)/) || [])[1] || "0";
  const prefix = slot === "0" ? "" : `/u/${slot}`;
  let busy = false;
  let hadIdentity = false;
  async function accountIdentity() {
    const email = String(window.WIZ_global_data?.oPEP7c || "").trim().toLowerCase();
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) return {email: "", hash: ""};
    const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(email));
    return {email, hash: [...new Uint8Array(digest)].map(b => b.toString(16).padStart(2, "0")).join("")};
  }
  async function update() {
    if (busy) return;
    const token = window.WIZ_global_data?.SNlM0e;
    if (!token) return;
    busy = true;
    try {
      const identity = await accountIdentity();
      if (hadIdentity && !identity.hash) return;
      if (identity.hash) hadIdentity = true;
      const url = `${prefix}/_/BardChatUi/data/batchexecute?rpcids=jSf9Qc&source-path=/usage`;
      const body = new URLSearchParams({"f.req": '[[["jSf9Qc","[]",null,"generic"]]]', at: token});
      const response = await fetch(url, {method: "POST", body});
      if (!response.ok) return;
      const text = await response.text();
      // Batchexecute is line-framed; only accept the response for the usage RPC.
      for (const line of text.split("\n")) {
        if (!line.includes("jSf9Qc")) continue;
        let outer;
        try { outer = JSON.parse(line); } catch (_) { continue; }
        const frame = Array.isArray(outer) && outer.find(row => Array.isArray(row) && row[1] === "jSf9Qc");
        if (!frame || typeof frame[2] !== "string") continue;
        const data = JSON.parse(frame[2]);
        if (!Array.isArray(data?.[1])) continue;
        const windows = data[1].filter(row => Array.isArray(row) && (row[2] === 1 || row[2] === 2))
          .map(row => ({kind: row[2], ratio: row[1], reset: row[3]?.[0]?.[0] || 0}));
        if (!windows.length || windows.some(w => !Number.isFinite(w.ratio) || w.ratio < 0 || w.ratio > 1.5)) continue;
        window.postMessage({type: eventName, slot, account_hash: identity.hash, account_email: identity.email, tier: data[0], windows}, location.origin);
        break;
      }
    } catch (_) {
      // A changed page or network failure should not disturb Gemini itself.
    } finally { busy = false; }
  }
  window.addEventListener("message", event => {
    if (event.source === window && event.origin === location.origin && event.data?.type === `${eventName}-refresh`) void update();
  });
  for (const delay of [1000, 5000, 15000]) setTimeout(update, delay);
  setInterval(update, 120000);
  document.addEventListener("visibilitychange", () => { if (!document.hidden) void update(); });
})();
