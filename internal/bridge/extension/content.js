(() => {
  const eventName = "ai-quota-monitor-gemini-v1";
  window.addEventListener("message", event => {
    if (event.source !== window || event.origin !== location.origin || event.data?.type !== eventName) return;
    chrome.runtime.sendMessage({type: eventName, slot: event.data.slot, account_hash: event.data.account_hash, account_email: event.data.account_email, tier: event.data.tier, windows: event.data.windows}, () => void chrome.runtime.lastError);
  });
  chrome.runtime.onMessage.addListener(message => {
    if (message?.type === `${eventName}-refresh`) window.postMessage({type: message.type}, location.origin);
  });
})();
