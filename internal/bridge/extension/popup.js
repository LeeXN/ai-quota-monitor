const origins = ["https://antigravity.google.com/*", "https://antigravity.static.usercontent.goog/*"];
const status = document.getElementById("status");
const enable = document.getElementById("enable");
const message = key => chrome.i18n.getMessage(key);
document.documentElement.lang = chrome.i18n.getUILanguage();
document.getElementById("title").textContent = message("popupTitle");
document.getElementById("description").textContent = message("popupDescription");
async function refresh() {
  const allowed = await chrome.permissions.contains({origins});
  enable.textContent = message(allowed ? "reenable" : "enable");
  status.textContent = message(allowed ? "enabled" : "permissionRequired");
}
enable.addEventListener("click", async () => {
  try {
    const allowed = await chrome.permissions.request({origins});
    if (!allowed) { status.textContent = message("permissionDenied"); return; }
    const result = await chrome.runtime.sendMessage({type: "enable-antigravity"});
    if (result?.ok) await refresh();
    else status.textContent = message("enableFailed");
  } catch (_) { status.textContent = message("enableFailed"); }
});
void refresh();
