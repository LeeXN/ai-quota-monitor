(() => {
  if (globalThis.__aiQuotaAntigravityContent) return;
  globalThis.__aiQuotaAntigravityContent = true;
  const eventName = "ai-quota-monitor-antigravity-v1";
  let signature = "", observedAt = 0, lastSent = 0, pending;
  const textOf = node => String(node?.innerText || "").trim();

  function panel() {
    if (!document.body || !globalThis.AGYQuotaParser) return null;
    let headings = [...document.querySelectorAll("h1,h2,h3,h4,[role=heading]")].filter(node => AGYQuotaParser.title.test(textOf(node)));
    if (!headings.length) {
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      let node, visited = 0;
      while ((node = walker.nextNode()) && visited++ < 30000) {
        if (AGYQuotaParser.title.test(String(node.nodeValue || "").trim()) && node.parentElement) { headings.push(node.parentElement); break; }
      }
    }
    for (const heading of headings) {
      let current = heading;
      for (let i = 0; current && i < 14; i++, current = current.parentElement) {
        const text = textOf(current);
        if (text.length > 30000) break;
        if (!/weekly limit remaining|five[ -]hour limit remaining/i.test(text)) continue;
        const value = AGYQuotaParser.parse(text);
        if (value) return value;
      }
    }
    return null;
  }

  async function identity() {
    // Only inspect account controls, never page bodies or browser credentials.
    const controls = document.querySelectorAll('[aria-label*="Google Account" i], [title*="Google Account" i]');
    for (const control of controls) {
      const label = `${control.getAttribute("aria-label") || ""} ${control.getAttribute("title") || ""}`;
      const email = (label.match(/[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}/i) || [])[0]?.toLowerCase();
      if (!email || email.length > 254) continue;
      const bytes = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(email));
      return {email, hash: [...new Uint8Array(bytes)].map(byte => byte.toString(16).padStart(2, "0")).join("")};
    }
    return {email: "", hash: ""};
  }

  async function scan() {
    const parsed = panel();
    if (!parsed) { signature = ""; return; }
    const next = JSON.stringify(parsed);
    if (next !== signature) { signature = next; observedAt = Math.floor(Date.now() / 1000); }
    if (Date.now() - lastSent < 2000) {
      clearTimeout(pending);
      pending = setTimeout(() => void scan(), 2000 - (Date.now() - lastSent));
      return;
    }
    lastSent = Date.now();
    const account = await identity();
    if (signature !== next) return;
    const windows = parsed.windows.map(({reset_after_sec, ...item}) => ({...item, ...(reset_after_sec ? {reset: observedAt + reset_after_sec} : {})}));
    chrome.runtime.sendMessage({type: eventName, plan: parsed.plan, windows, observed_at: observedAt, account_email: account.email, account_hash: account.hash}, () => void chrome.runtime.lastError);
  }
  function schedule() { clearTimeout(pending); pending = setTimeout(() => void scan(), 500); }
  const observer = new MutationObserver(schedule);
  observer.observe(document.documentElement, {childList: true, subtree: true, characterData: true});
  document.addEventListener("visibilitychange", () => { if (!document.hidden) schedule(); });
  setInterval(() => void scan(), 120000);
  schedule();
})();
