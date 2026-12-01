const origins = ["https://antigravity.google.com/*", "https://antigravity.static.usercontent.goog/*"];
const status = document.getElementById("status");
const enable = document.getElementById("enable");
async function refresh() {
  const allowed = await chrome.permissions.contains({origins});
  enable.textContent = allowed ? "重新启用网页采集" : "启用 Antigravity 网页采集";
  status.textContent = allowed ? "已启用。请刷新各账号页面并打开 Models & Usage。" : "需允许读取 Antigravity 网页中显示的额度。";
}
enable.addEventListener("click", async () => {
  try {
    const allowed = await chrome.permissions.request({origins});
    if (!allowed) { status.textContent = "未授权网页读取。"; return; }
    const result = await chrome.runtime.sendMessage({type: "enable-antigravity"});
    if (result?.ok) await refresh();
    else status.textContent = "启用失败，请重新加载扩展后重试。";
  } catch (_) { status.textContent = "启用失败，请重新加载扩展后重试。"; }
});
void refresh();
