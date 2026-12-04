"use strict";

const byID = id => document.getElementById(id);
const refreshButton = byID("refresh");
const quotaList = byID("quota-list");
const balanceList = byID("balance-list");
const settingsDialog = byID("settings-dialog");
const settingsForm = byID("settings-form");
const saveButton = byID("save-settings");
const reloadButton = byID("reload");
const detailsDialog = byID("details-dialog");
const planDialog = byID("plan-dialog");
const planForm = byID("plan-form");
const settingsTabs = [...document.querySelectorAll("[data-pane]")];
let language = "zh-CN";
let percentage = new Intl.NumberFormat(language, { maximumFractionDigits: 1 });
let clock = new Intl.DateTimeFormat(language, { hour: "2-digit", minute: "2-digit" });
const overviewLimit = 4;

let dashboard;
let refreshTimer;
let statusRequest;
let settingsReady = false;
let settingsBusy = false;
let bridgeInfo = { accounts: [], path: "" };
let activePane = "sources";
let fields = [];
let newAccounts = [];
let editingPlan;
const selectedAccounts = new Map();
let pendingDetail = new URLSearchParams(location.search).get("source");

// Capture only the original interface nodes. User-provided names and values
// are inserted later and stay exactly as the user entered them.
const staticText = [];
const walker = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_TEXT);
while (walker.nextNode()) {
  const node = walker.currentNode;
  const match = node.nodeValue.match(/^(\s*)(.*?)(\s*)$/s);
  if (match && match[2]) staticText.push({node, before: match[1], key: match[2], after: match[3]});
}
const staticAttributes = [];
for (const node of document.querySelectorAll("[aria-label], [placeholder], [title]")) {
  for (const attribute of ["aria-label", "placeholder", "title"]) {
    if (node.hasAttribute(attribute)) staticAttributes.push({node, attribute, key: node.getAttribute(attribute)});
  }
}

function t(key, values = {}) {
  const template = language === "en" ? (globalThis.quotaTranslations?.[key] ?? key) : key;
  return template.replace(/\{(\w+)\}/g, (match, name) =>
    Object.prototype.hasOwnProperty.call(values, name) ? String(values[name]) : match);
}

function setLanguage(value) {
  const next = value === "en" ? "en" : "zh-CN";
  if (next === language && document.documentElement.lang === next) return;
  language = next;
  document.documentElement.lang = language;
  percentage = new Intl.NumberFormat(language, {maximumFractionDigits: 1});
  clock = new Intl.DateTimeFormat(language, {hour: "2-digit", minute: "2-digit"});
  for (const item of staticText) {
    if (item.node.isConnected) item.node.nodeValue = item.before + t(item.key) + item.after;
  }
  for (const item of staticAttributes) {
    if (item.node.isConnected) item.node.setAttribute(item.attribute, t(item.key));
  }
}

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text != null) node.textContent = text;
  return node;
}

function button(label, action, className) {
  const node = element("button", className, label);
  node.type = "button";
  node.addEventListener("click", action);
  return node;
}

function notice(target, message = "") {
  target.textContent = message;
  target.hidden = !message;
}

async function request(path, options) {
  const response = await fetch(path, options);
  if (response.status === 204) return;
  const data = await response.json().catch(() => null);
  if (!response.ok || data == null) {
    throw new Error(data?.error || t("请求失败（{status}）", {status: response.status}));
  }
  return data;
}

function writeSettings(path, method, data) {
  return request(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(data),
  });
}

function resetText(value) {
  const time = Date.parse(value);
  if (!Number.isFinite(time)) return "";
  const minutes = Math.ceil((time - Date.now()) / 60000);
  if (minutes <= 0) return t("即将重置");
  if (minutes >= 1440) {
    const hours = Math.floor((minutes % 1440) / 60);
    return t("{n} 天", {n: Math.floor(minutes / 1440)}) +
      (hours ? " " + t("{n} 小时", {n: hours}) : "") + t("后重置");
  }
  if (minutes >= 60) {
    const rest = minutes % 60;
    return t("{n} 小时", {n: Math.floor(minutes / 60)}) +
      (rest ? " " + t("{n} 分", {n: rest}) : "") + t("后重置");
  }
  return t("{n} 分钟", {n: minutes}) + t("后重置");
}

function quotaLine(window) {
  const remaining = Math.min(100, Math.max(0, Number(window.remaining_pct) || 0));
  const warning = remaining <= (dashboard?.warn_below_pct ?? 20);
  const tone = remaining <= 0.01 ? " quota-exhausted" : warning ? " quota-warning" : "";
  const label = element("span", "window-label", window.label || window.id);
  label.title = label.textContent;
  const meter = element("progress");
  meter.max = 100;
  meter.value = remaining;
  meter.setAttribute("aria-label", t("{label}剩余额度", {label: label.textContent}));
  const percent = element("span", "quota-pct", `${percentage.format(remaining)}%`);
  const reset = element("span", "quota-reset", resetText(window.resets_at));
  const row = element("div", "quota-line" + tone);
  row.append(label, meter, percent, reset);
  return row;
}

function quotaRow(snapshot, accounts) {
  const windows = snapshot.windows ?? [];
  const row = element("li", "quota-row");
  const name = element("div", "quota-name");
  name.append(element("h2", "", snapshot.name));
  if (accounts.length > 1) {
    const select = element("select", "account-select");
    select.setAttribute("aria-label", t("{name}账号", {name: snapshot.name}));
    for (const account of accounts) {
      const option = element("option", "", account.account || account.name || t("账号未识别"));
      option.value = account.id;
      select.append(option);
    }
    select.value = snapshot.id;
    select.addEventListener("change", () => { selectedAccounts.set(snapshot.source_id || snapshot.id, select.value); renderDashboard(dashboard); });
    name.append(select);
  } else {
    name.append(element("p", "quota-plan", snapshot.account || t("账号未识别")));
  }
  if ((snapshot.status === "unavailable" || snapshot.status === "error") && (windows.length || snapshot.extras?.length)) {
    name.append(element("p", "quota-plan", t("数据未更新")));
  }
  if (snapshot.plan) name.append(element("p", "quota-plan", snapshot.plan));

  const metrics = element("div", "quota-windows");
  if (snapshot.display_type === "balance" && snapshot.extras?.length > 0) {
    for (const metric of snapshot.extras.slice(0, overviewLimit)) {
      const line = element("div", "balance-line");
      line.append(element("span", "", metric.label), element("span", "balance-value", metric.value));
      metrics.append(line);
    }
  } else if (windows.length > 0) {
    metrics.append(...windows.slice(0, overviewLimit).map(quotaLine));
  } else if (snapshot.extras?.length > 0 && snapshot.status === "ok") {
    const metric = snapshot.extras[0];
    metrics.append(element("p", "", `${metric.label} ${metric.value}`));
  } else {
    const emptyText = snapshot.type === "gemini_desktop" ? t("等待同步或额度不可用") :
      snapshot.display_type === "balance" ? t("暂无余额") : t("暂无额度");
    const text = snapshot.status === "loading" ? t("正在获取…") : snapshot.status === "error" ? t("采集失败") : emptyText;
    const tone = snapshot.status === "error" ? "quota-exhausted" : "muted";
    metrics.append(element("p", tone, text));
  }

  const count = snapshot.display_type === "balance" ? (snapshot.extras?.length || 0) : windows.length;
  const label = count > overviewLimit ? t("还有 {n} 项", {n: count - overviewLimit}) : t("详情");
  const action = button(label, () => showDetails(snapshot), "text-button");
  action.setAttribute("aria-label", t("{name}详情", {name: snapshot.name}));
  row.append(name, metrics, action);
  return row;
}

function renderDashboard(data) {
  dashboard = data;
  setLanguage(data.language);
  document.documentElement.dataset.theme = data.theme || "system";
  const time = new Date(data.updated_at);
  const info = data.refreshing ? t("正在更新额度…") : time.getUTCFullYear() > 1 ? t("更新于 {time}", {time: clock.format(time)}) : t("等待采集");
  byID("update-line").textContent = data.demo_mode ? t("演示数据 · {info}", {info}) : info;
  const snapshots = data.snapshots || [];
  const group = entries => {
    const groups = new Map();
    for (const entry of entries) {
      const key = entry.source_id || entry.id;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(entry);
    }
    return [...groups].map(([key, accounts]) => {
      const selected = accounts.find(account => account.id === selectedAccounts.get(key)) || accounts[0];
      return quotaRow(selected, accounts);
    });
  };
  const quotas = snapshots.filter(snapshot => snapshot.display_type !== "balance");
  const balances = snapshots.filter(snapshot => snapshot.display_type === "balance");
  if (quotas.length > 0) {
    quotaList.replaceChildren(...group(quotas));
  } else {
    const empty = element("li", "empty-row");
    empty.append(element("p", "muted", t("暂无启用的采集源。")), button(t("前往设置"), () => openSettings()));
    quotaList.replaceChildren(empty);
  }
  if (balances.length > 0) {
    balanceList.replaceChildren(...group(balances));
  } else {
    const empty = element("li", "empty-row");
    empty.append(element("p", "muted", t("暂无 API 余额采集源。")), button(t("添加 API 余额"), () => openSettings(undefined, "balance")));
    balanceList.replaceChildren(empty);
  }
  byID("board").hidden = false;
  if (pendingDetail && !data.refreshing) {
    const match = snapshots.find(snapshot => snapshot.id === pendingDetail);
    pendingDetail = null;
    if (match && !detailsDialog.open) showDetails(match);
  }
}

function scheduleRefresh() {
  clearTimeout(refreshTimer);
  if (settingsDialog.open || statusRequest) return;
  const seconds = dashboard?.refreshing ? 1 : dashboard?.refresh_interval_sec || 600;
  refreshTimer = setTimeout(() => loadStatus(), Math.min(seconds * 1000, 2147483647));
}

async function loadStatus(refresh = false) {
  clearTimeout(refreshTimer);
  statusRequest?.abort();
  const controller = new AbortController();
  statusRequest = controller;
  refreshButton.disabled = true;
  refreshButton.textContent = t("刷新中…");
  notice(byID("page-error"));
  try {
    const data = await request(refresh ? "/api/refresh" : "/api/status", {
      method: refresh ? "POST" : "GET",
      signal: controller.signal,
    });
    if (statusRequest === controller) renderDashboard(data);
  } catch (error) {
    if (error.name !== "AbortError" && statusRequest === controller) {
      if (!dashboard) byID("update-line").textContent = t("等待采集");
      notice(byID("page-error"), t("读取额度失败。{error}", {error: error.message}));
    }
  } finally {
    if (statusRequest === controller) {
      statusRequest = null;
      refreshButton.disabled = false;
      refreshButton.textContent = t("刷新");
      scheduleRefresh();
    }
  }
}

function showDetails(snapshot) {
  byID("details-title").textContent = snapshot.name;
  const body = byID("details-body");
  body.replaceChildren();
  if (snapshot.message) body.append(element("p", "detail-description", snapshot.message));
  body.append(element("p", "hint", t("账号：{account}", {account: snapshot.account || t("未识别，可在采集源设置中填写")})));
  const windows = snapshot.windows ?? [];
  for (const window of windows) {
    const block = element("div", "details-window");
    block.append(quotaLine(window));
    if (window.used != null && window.limit != null) {
      const used = `${percentage.format(window.used)} / ${percentage.format(window.limit)}`;
      block.append(element("p", "hint absolute-use", t("已用 {used} {unit}", {used, unit: window.unit || ""})));
    }
    body.append(block);
  }
  if (snapshot.extras?.length) {
    const metrics = element("dl", "metrics");
    for (const metric of snapshot.extras) {
      metrics.append(element("dt", "", metric.label), element("dd", "", metric.value));
    }
    body.append(metrics);
  }
  if (!windows.length && !snapshot.extras?.length) body.append(element("p", "muted", t("暂无额度数据。")));
  if (snapshot.raw_response != null) {
    const raw = element("details", "raw");
    raw.append(element("summary", "", t("原始响应")), element("pre", "", JSON.stringify(snapshot.raw_response, null, 2)));
    body.append(raw);
  }

  const actions = byID("details-actions");
  actions.replaceChildren();
  if (/^https?:\/\//i.test(snapshot.link_url || "")) {
    const link = element("a", "", snapshot.type === "gemini_desktop" ? t("打开 Gemini 用量 ↗") : t("打开订阅管理 ↗"));
    link.href = snapshot.link_url;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    actions.append(link);
  }
  actions.append(button(t("采集源设置"), () => {
    detailsDialog.close();
    openSettings(snapshot.source_id || snapshot.id);
  }));
  detailsDialog.showModal();
}

const credentialNotes = {
  openai_codex: ["登录 Codex 后可自动读取本机凭证。", "自动查找 Codex 凭证", "例如 CODEX_ACCESS_TOKEN"],
  gemini_code_assist: ["登录 Gemini CLI 后可自动读取本机凭证。", "自动查找 Gemini 凭证", "例如 GEMINI_OAUTH_TOKEN"],
  antigravity: ["默认尝试读取本机 Antigravity 或 Gemini 凭证。", "自动查找本机凭证", "例如 ANTIGRAVITY_OAUTH_TOKEN"],
  claude_code: ["登录 Claude Code 后可自动读取本机凭证。", "自动查找 Claude Code 凭证", "例如 CLAUDE_OAUTH_TOKEN"],
  http_json: ["可使用凭证文件、环境变量或手动 Token。", "粘贴本机文件路径", "填写环境变量名"],
};

function track(control, key, source, read) {
  const value = read || (() => {
    if (control.type === "checkbox") return control.checked;
    if (control.type === "number") return control.valueAsNumber;
    return control.value.trim();
  });
  fields.push({ control, key, source, value, initial: value() });
}

function sourceInput(source, key, label, options = {}) {
  const field = element("label", "field");
  const control = element("input");
  control.type = options.secret ? "password" : "text";
  control.spellcheck = false;
  control.autocomplete = "off";
  control.required = Boolean(options.required);
  const localizedName = key === "name" && source.display_name && source.display_name !== source.name;
  control.value = options.secret ? "" : localizedName ? source.display_name : source[key];
  control.placeholder = options.placeholder || "";
  field.append(element("span", "", label), control);
  if (!options.secret) {
    track(control, key, source.key, localizedName
      ? () => control.value.trim() === source.display_name ? source.name : control.value.trim()
      : undefined);
  }
  return { field, control };
}

function sourceCheckbox(source, key, label, className = "checkbox-field") {
  const field = element("label", className);
  const control = element("input");
  control.type = "checkbox";
  control.checked = source[key];
  field.append(control, element("span", "", label));
  track(control, key, source.key);
  return { field, control };
}

function credentialFields(source, body) {
  const [note, fileHint, envHint] = credentialNotes[source.kind].map(item => t(item));
  body.append(element("p", "hint", source.is_account ? t("请为这个账号填写独立凭证文件、环境变量或 Token，不会自动沿用默认账号。") : note));
  const grid = element("div", "field-grid");
  grid.append(
    sourceInput(source, "cred_file", t("凭证文件"), { placeholder: source.cred_file_hint || fileHint }).field,
    sourceInput(source, "token_env", t("Token 环境变量"), { placeholder: envHint }).field,
  );
  const token = sourceInput(source, "token", t("手动 Token"), {
    secret: true,
    placeholder: source.has_token ? t("已设置，留空保留") : t("可选"),
  });
  token.field.classList.add("full-width");
  grid.append(token.field);
  let clearToken;
  if (source.has_token) {
    const field = element("label", "checkbox-field full-width");
    clearToken = element("input");
    clearToken.type = "checkbox";
    clearToken.addEventListener("change", () => { token.control.disabled = clearToken.checked; });
    field.append(clearToken, element("span", "", t("清除已设置的 Token")));
    grid.append(field);
  }
  track(token.control, "token", source.key, () => clearToken?.checked ? "" : token.control.value.trim() || undefined);
  body.append(grid, element("p", "hint", t("依次读取手动 Token、环境变量和凭证文件。手动 Token 保存在本机设置文件中。")));
}

function sourceRow(source) {
  const row = element("div", "source-row");
  const details = element("details");
  const summary = element("summary", "", source.display_name || source.name);
  if (source.display_type === "balance") summary.append(element("span", "source-kind", t("API 余额")));
  const body = element("div", "source-fields");
  if (source.kind === "gemini_desktop") {
    body.append(element("p", "hint", t("连接器自动发现浏览器中已登录的 Gemini 账号并读取用量；账号名称和额度仅发送到本机，登录令牌留在浏览器。")));
    body.append(connectorControls());
    const accountField = element("label", "field");
    const accountSelect = element("select");
    const hidden = new Set(source.hidden_bridge_accounts || []);
    const none = element("option", "", source.is_account ? t("请选择账号") : t("自动显示所有未移除账号"));
    none.value = "";
    accountSelect.append(none);
    for (const account of bridgeInfo.accounts || []) {
      if (hidden.has(account.identity_key) && account.id !== source.bridge_account) continue;
      const option = element("option", "", account.label);
      option.value = account.id;
      accountSelect.append(option);
    }
    if (source.bridge_account && ![...accountSelect.options].some(option => option.value === source.bridge_account)) {
      const old = element("option", "", t("已选择的账号（尚无近期数据）"));
      old.value = source.bridge_account;
      accountSelect.append(old);
    }
    accountSelect.value = source.bridge_account || "";
    track(accountSelect, "bridge_account", source.key);
    accountField.append(element("span", "", t("Gemini 账号")), accountSelect);
    body.append(accountField);
    if (!source.is_account) appendDiscoveredAccounts(source, body, hidden);
  } else if (source.official_client && source.kind === "antigravity") {
    body.append(element("p", "hint", source.is_account
      ? t("agy 只能直接读取当前登录账号。切换到该账号后，可采集当前用量并保留快照；也可指定由该账号独立更新的 JSON 文件。")
      : t("自动调用已登录的 Antigravity CLI（agy）。也可在浏览器连接器中启用 Antigravity，然后在各账号的网页打开 Models & Usage 同步额度。")));
    if (!source.is_account) {
      body.append(connectorControls(true));
      appendDiscoveredAccounts(source, body, new Set(source.hidden_bridge_accounts || []), bridgeInfo.antigravity_accounts || []);
    }
    body.append(sourceInput(source, "agy_usage_file", t("独立账号的 agy 用量文件（可选）"), {placeholder: t("例如 D:\\quota\\account.json")}).field);
    if (source.is_account) {
      body.append(source.draft
        ? element("p", "hint", t("保存账号后可采集当前登录的 agy 账号。"))
        : button(t("采集当前登录的 agy 账号"), () => captureAGY(source)));
    }
  } else if (source.official_client && source.kind === "gemini_code_assist") {
    body.append(element("p", "hint", t("Gemini 桌面应用与 Gemini CLI 独立登录。请在 Gemini CLI 的 /stats 查看用量。")));
  }
  if (source.use_credentials) credentialFields(source, body);

  const options = element("div", "field-grid");
  options.append(sourceInput(source, "name", t("显示名称"), { required: true }).field);
  options.append(sourceInput(source, "account_label", t("账号名称（自动识别不到时使用）"), { placeholder: t("例如 work@example.com") }).field);
  if (source.kind !== "gemini_desktop") {
    options.append(sourceInput(source, "proxy_url", t("代理地址"), { placeholder: t("留空继承全局设置") }).field);
  }
  if (!source.official_client && (source.kind === "gemini_code_assist" || source.kind === "antigravity")) {
    options.append(sourceInput(source, "project_id", t("Google Cloud 项目 ID"), { placeholder: t("留空自动查找") }).field);
  }
  if (!source.official_client && !source.is_account && source.kind === "gemini_code_assist") {
    options.append(sourceCheckbox(source, "cli_fallback", t("失败时尝试 Gemini CLI")).field);
  }
  if (source.kind === "openai_codex") {
    options.append(sourceCheckbox(source, "check_reset_credits", t("查询手动重置次数"), "checkbox-field full-width").field);
  }
  if (source.use_credentials) {
    const advanced = element("details", "advanced");
    advanced.append(element("summary", "", t("连接与显示选项")), options);
    body.append(advanced);
  } else {
    body.append(options);
  }
  if (source.plan) {
    const actions = element("div", "plan-actions");
    actions.append(
      button(t("编辑接口"), () => openPlan(source)),
      button(t("删除采集源"), () => removePlan(source)),
    );
    body.append(actions);
  }
  const accountKinds = ["openai_codex", "gemini_desktop", "antigravity", "claude_code", "gemini_code_assist"];
  if (source.is_account || accountKinds.includes(source.kind) || (source.kind === "http_json" && source.use_credentials)) {
    const actions = element("div", "plan-actions");
    if (source.draft) actions.append(button(t("放弃新增账号"), () => {
      fields = fields.filter(entry => entry.source !== source.key);
      newAccounts = newAccounts.filter(account => account.id !== source.id);
      row.remove();
    }));
    else if (source.is_account) actions.append(button(t("删除此账号"), () => removeAccount(source)));
    else actions.append(button(t("添加账号"), () => addAccount(source)));
    body.append(actions);
  }

  const enabled = sourceCheckbox(source, "enabled", source.enabled ? t("已启用") : t("已停用"), "source-toggle");
  enabled.control.setAttribute("role", "switch");
  enabled.control.setAttribute("aria-label", t("启用 {name}", {name: source.display_name || source.name}));
  enabled.control.addEventListener("change", () => {
    enabled.field.lastElementChild.textContent = enabled.control.checked ? t("已启用") : t("已停用");
  });
  details.append(summary, body);
  row.append(details, enabled.field);
  return { row, details, summary };
}

function selectPane(pane) {
  activePane = pane;
  for (const tab of settingsTabs) {
    const selected = tab.dataset.pane === pane;
    tab.setAttribute("aria-pressed", String(selected));
    byID(tab.getAttribute("aria-controls")).hidden = !settingsReady || !selected;
  }
}

function renderSettings(data, sourceID) {
  fields = [];
  newAccounts = [];
  const list = byID("source-list");
  list.replaceChildren();
  let selected;
  for (const source of data.providers) {
    const view = sourceRow(source);
    list.append(view.row);
    if (source.id === sourceID && !selected) selected = view;
  }
  if (!list.hasChildNodes()) list.append(element("p", "muted", t("采集定义里暂无采集源。")));
  byID("definition-path").textContent = data.config_path;
  for (const control of byID("general-pane").querySelectorAll("[name]")) {
    if (control.name === "refresh_interval_sec") {
      const unit = byID("refresh-unit");
      unit.value = data.refresh_interval_sec % 60 === 0 ? "60" : "1";
      control.value = data.refresh_interval_sec / Number(unit.value);
      track(control, control.name, undefined, () => control.valueAsNumber * Number(unit.value));
      continue;
    }
    if (control.type === "checkbox") {
      control.checked = data[control.name];
    } else {
      control.value = data[control.name];
      if (control.name === "language" && !control.value) control.value = "zh-CN";
      else if (control.tagName === "SELECT" && !control.value) control.value = "system";
    }
    track(control, control.name);
  }
  byID("settings-loading").hidden = true;
  settingsReady = true;
  selectPane(activePane);
  if (selected) {
    selected.details.open = true;
    selected.summary.focus();
  }
}

function setSettingsBusy(busy) {
  settingsBusy = busy;
  byID("sources-pane").inert = busy;
  byID("general-pane").inert = busy;
  byID("close-settings").disabled = busy;
  byID("cancel-settings").disabled = busy;
  reloadButton.disabled = busy;
  saveButton.disabled = busy || !settingsReady;
}

async function openSettings(sourceID, addType) {
  if (settingsDialog.open) return;
  clearTimeout(refreshTimer);
  settingsReady = false;
  selectPane("sources");
  notice(byID("settings-error"));
  byID("settings-loading").hidden = false;
  setSettingsBusy(true);
  settingsDialog.showModal();
  try {
    const [settings, bridge] = await Promise.all([request("/api/settings"), request("/api/bridge")]);
    bridgeInfo = bridge;
    setLanguage(settings.language);
    renderSettings(settings, sourceID);
  } catch (error) {
    byID("settings-loading").hidden = true;
    notice(byID("settings-error"), t("读取设置失败。{error}", {error: error.message}));
  } finally {
    setSettingsBusy(false);
  }
  if (addType && settingsReady) openPlan(undefined, addType);
}

function connectorControls(antigravity = false) {
  const box = element("div", "bridge-instructions");
  const status = element("p", "hint");
  status.setAttribute("role", "status");
  const details = element("div");
  function showStatus(state) {
    status.textContent = state?.current
      ? t("最近有 {current} 个浏览器配置确认运行 v{version}。", {current: state.current, version: state.version})
      : t("尚未收到当前版本的浏览器确认。");
    if (state?.older) status.textContent += " " + t("另有 {older} 个配置仍在运行其他版本。", {older: state.older});
  }
  showStatus(bridgeInfo.connector);
  const install = button(t("安装或更新浏览器连接器"), async () => {
    install.disabled = true;
    status.textContent = t("正在更新连接器文件…");
    try {
      const result = await writeSettings("/api/bridge", "POST", {});
      bridgeInfo.connector = result.connector;
      showStatus(result.connector);
      details.replaceChildren(
        element("p", "hint", t("已准备 v{version}。首次安装请在 Chrome 或 Edge 扩展管理页开启开发者模式，选择「加载已解压的扩展程序」和以下目录。", {version: result.connector.version})),
        element("code", "", result.path),
        button(t("复制目录"), async () => {
          try { await navigator.clipboard.writeText(result.path); } catch (_) { status.textContent = t("请手动复制上方目录。"); }
        }),
        element("p", "hint", t("从 v1.2 或更早版本升级，请在扩展管理页点一次「重新加载」。从 v1.3 起，浏览器运行时会自动检查并加载新版。")),
      );
      if (antigravity) details.append(element("p", "hint", t("在连接器中启用 Antigravity 网页采集，刷新各账号网页并打开 Models & Usage。")));
      // Watch for the browser acknowledgement while this control remains mounted.
      for (let i = 0; i < 20 && (!bridgeInfo.connector.current || bridgeInfo.connector.older); i++) {
        await new Promise(resolve => setTimeout(resolve, 4000));
        if (!box.isConnected || !settingsDialog.open) return;
        const info = await request("/api/bridge");
        bridgeInfo.connector = info.connector;
        showStatus(info.connector);
      }
    } catch (error) { status.textContent = error.message; }
    finally { install.disabled = false; }
  });
  box.append(install, status, details);
  return box;
}

function addAccount(source) {
  if (settingsBusy) return;
  const id = "account-" + Array.from(crypto.getRandomValues(new Uint8Array(16)),
    byte => byte.toString(16).padStart(2, "0")).join("");
  newAccounts.push({id, base_id: source.id});
  const draft = {...source, id, key: id, name: source.name + " · 新账号",
    display_name: (source.display_name || source.name) + t(" · 新账号"), draft: true,
    is_account: true, plan: null, account_label: "", bridge_account: "", agy_usage_file: "",
    token_env: "", cred_file: "", cred_file_hint: "", has_token: false, cli_fallback: false};
  const view = sourceRow(draft);
  byID("source-list").append(view.row);
  view.details.open = true;
  view.summary.focus();
}

async function removeAccount(source) {
  if (!canEditPlans()) return;
  const found = (bridgeInfo.accounts || []).find(account => account.id === source.bridge_account);
  const label = found?.email || found?.label || source.account_label || source.name;
  const message = source.kind === "gemini_desktop" && source.bridge_account
    ? t("立即删除“{label}”的自定义账号配置并停止监控？要保留名称和绑定，请在主采集源中取消勾选此账号。", {label})
    : t("删除账号“{label}”及其本地设置？", {label});
  if (!window.confirm(message)) return;
  setSettingsBusy(true);
  try {
    await writeSettings("/api/accounts", "DELETE", {id: source.id});
    bridgeInfo = await request("/api/bridge");
    renderSettings(await request("/api/settings"));
    loadStatus(true);
  } catch (error) { notice(byID("settings-error"), error.message); }
  finally { setSettingsBusy(false); }
}

function appendDiscoveredAccounts(source, body, hidden, accounts = bridgeInfo.accounts || []) {
  const groups = new Map();
  for (const account of accounts) {
    const key = account.identity_key || account.id;
    if (!groups.has(key)) groups.set(key, account);
  }
  for (const key of hidden) if (!groups.has(key)) groups.set(key, {identity_key: key, label: t("账号 {id}", {id: key.slice(-8)})});
  if (!groups.size) return;
  const section = element("div", "discovered-accounts");
  section.append(element("strong", "", t("监控的浏览器账号")), element("p", "hint", t("勾选要显示的账号，点击「保存并刷新」生效。取消可放弃本次勾选。")));
  const checkboxes = [];
  for (const [key, account] of groups) {
    const label = account.email || account.label;
    const row = element("label", "discovered-account");
    const control = element("input");
    control.type = "checkbox";
    control.checked = !hidden.has(key);
    control.setAttribute("aria-label", t("监控 {label}", {label}));
    fields.push({control, initial: control.checked, value: () => control.checked,
      visibility: {base_id: source.id, binding: account.id, identity_key: key}});
    row.append(element("span", "account-description", label), control);
    section.append(row);
    checkboxes.push(control);
  }
  if (groups.size > 1) section.append(button(t("监控全部账号"), () => {
    for (const control of checkboxes) control.checked = true;
  }));
  body.append(section);
}

async function captureAGY(source) {
  if (!canEditPlans()) return;
  setSettingsBusy(true);
  try {
    await writeSettings("/api/accounts/agy-capture", "POST", {id: source.id});
    renderSettings(await request("/api/settings"), source.id);
  } catch (error) { notice(byID("settings-error"), error.message); }
  finally { setSettingsBusy(false); }
}

function changedFields(validate = false) {
  const patch = {};
  const drafts = new Set(newAccounts.map(account => account.id));
  if (newAccounts.length) patch.new_accounts = newAccounts;
  for (const entry of fields) {
    const value = entry.value();
    if (Object.is(value, entry.initial) && !drafts.has(entry.source)) continue;
    if (validate && !entry.control.validity.valid) {
      const pane = entry.source ? "sources" : "general";
      selectPane(pane);
      for (let node = entry.control.parentElement; node && node !== settingsForm; node = node.parentElement) {
        if (node.tagName === "DETAILS") node.open = true;
      }
      entry.control.reportValidity();
      return null;
    }
    if (entry.visibility) {
      (patch.visibility ??= []).push({...entry.visibility, visible: value});
    } else if (entry.source) {
      patch.providers ??= Object.create(null);
      patch.providers[entry.source] ??= {};
      patch.providers[entry.source][entry.key] = value;
    } else {
      patch[entry.key] = value;
    }
  }
  return patch;
}

async function saveSettings(event) {
  event.preventDefault();
  if (settingsBusy || !settingsReady) return;
  notice(byID("settings-error"));
  const patch = changedFields(true);
  if (patch == null) return;
  if (!Object.keys(patch).length) {
    settingsDialog.close();
    loadStatus(true);
    return;
  }
  setSettingsBusy(true);
  saveButton.textContent = t("保存中…");
  try {
    await writeSettings("/api/settings", "PUT", patch);
    if (patch.language) setLanguage(patch.language);
    settingsDialog.close();
    loadStatus(true);
  } catch (error) {
    notice(byID("settings-error"), error.message);
  } finally {
    saveButton.textContent = t("保存并刷新");
    setSettingsBusy(false);
  }
}

async function reloadDefinitions() {
  if (settingsBusy) return;
  if (Object.keys(changedFields()).length) {
    notice(byID("settings-error"), t("请先保存或取消本次修改，再重新读取采集定义。"));
    return;
  }
  notice(byID("settings-error"));
  setSettingsBusy(true);
  reloadButton.textContent = t("读取中…");
  try {
    await writeSettings("/api/settings/reload", "POST", {});
    bridgeInfo = await request("/api/bridge");
    renderSettings(await request("/api/settings"));
    loadStatus(true);
  } catch (error) {
    notice(byID("settings-error"), error.message);
  } finally {
    reloadButton.textContent = t("重新读取");
    setSettingsBusy(false);
  }
}

function canEditPlans() {
  if (settingsBusy) return false;
  if (Object.keys(changedFields()).length) {
    notice(byID("settings-error"), t("请先保存或取消当前设置，再修改采集源。"));
    return false;
  }
  notice(byID("settings-error"));
  return true;
}

function planField(label, value, placeholder) {
  const field = element("label", "field");
  const input = element("input");
  input.type = "text";
  input.value = value || "";
  input.placeholder = placeholder || "";
  input.spellcheck = false;
  field.append(element("span", "", label), input);
  return { field, input };
}

function addPlanWindow(value = {}) {
  const row = element("div", "plan-window");
  const grid = element("div", "field-grid");
  const label = planField(t("额度名称"), value.label, t("例如 5 小时额度"));
  label.input.className = "plan-window-label";
  label.input.required = true;
  const kind = element("label", "field");
  const select = element("select", "plan-window-type");
  const types = [
    ["remaining_pct", t("剩余百分比（0–100）")],
    ["used_pct", t("已用百分比（0–100）")],
    ["remaining_fraction", t("剩余比例（0–1）")],
    ["used_fraction", t("已用比例（0–1）")],
    ["used", t("已用数量 / 总量")],
    ["remaining", t("剩余数量 / 总量")],
  ];
  for (const [id, name] of types) {
    const option = element("option", "", name);
    option.value = id;
    select.append(option);
  }
  select.value = value.value_type || "remaining_pct";
  kind.append(element("span", "", t("数值类型")), select);
  const path = planField(t("数值字段路径"), value.value_path, t("例如 data.remaining_percent"));
  path.input.className = "plan-window-path";
  path.input.required = true;
  const limit = planField(t("总量字段路径"), value.limit_path, t("例如 data.limit"));
  limit.input.className = "plan-window-limit";
  const reset = planField(t("重置时间字段路径（可选）"), value.reset_path, t("例如 data.reset_at"));
  reset.input.className = "plan-window-reset";
  function updateLimit() {
    const needsLimit = planForm.elements.display_type.value !== "balance" && (select.value === "used" || select.value === "remaining");
    limit.field.hidden = !needsLimit;
    limit.input.required = needsLimit;
    limit.input.disabled = !needsLimit;
  }
  select.addEventListener("change", updateLimit);
  updateLimit();
  grid.append(label.field, kind, path.field, limit.field, reset.field);
  const actions = element("div", "plan-window-actions");
  actions.append(button(t("移除额度字段"), () => {
    if (byID("plan-windows").children.length > 1) row.remove();
    else notice(byID("plan-error"), t("请至少保留一个额度字段。"));
  }, "text-button"));
  row.append(grid, actions);
  byID("plan-windows").append(row);
}

function addPlanBalance(value = {}) {
  const row = element("div", "plan-window");
  const grid = element("div", "field-grid");
  const label = planField(t("余额名称"), value.label, t("例如 API 可用余额"));
  label.input.className = "plan-balance-label";
  label.input.required = true;
  const path = planField(t("金额字段路径"), value.value_path, t("例如 data.balance"));
  path.input.className = "plan-balance-path";
  path.input.required = true;
  const currency = planField(t("币种（可选）"), value.currency, t("例如 USD 或 CNY"));
  currency.input.className = "plan-balance-currency";
  const currencyPath = planField(t("币种字段路径（可选）"), value.currency_path, t("例如 data.currency"));
  currencyPath.input.className = "plan-balance-currency-path";
  grid.append(label.field, path.field, currency.field, currencyPath.field);
  const actions = element("div", "plan-window-actions");
  actions.append(button(t("移除余额字段"), () => {
    if (byID("plan-balances").children.length > 1) row.remove();
    else notice(byID("plan-error"), t("请至少保留一个余额字段。"));
  }, "text-button"));
  row.append(grid, actions);
  byID("plan-balances").append(row);
}

function updatePlanForm() {
  const method = planForm.elements.method.value;
  const mode = planForm.elements.auth_mode.value;
  const isBalance = planForm.elements.display_type.value === "balance";
  byID("quota-fields").hidden = isBalance;
  byID("balance-fields").hidden = !isBalance;
  for (const control of byID("quota-fields").querySelectorAll("input,select")) control.disabled = isBalance;
  for (const control of byID("balance-fields").querySelectorAll("input,select")) control.disabled = !isBalance;
  for (const select of byID("quota-fields").querySelectorAll(".plan-window-type")) select.dispatchEvent(new Event("change"));
  byID("plan-body-field").hidden = method !== "POST";
  const named = mode === "header" || mode === "query";
  byID("plan-auth-name-field").hidden = !named;
  planForm.elements.auth_name.required = named;
  planForm.elements.auth_name.disabled = !named;
  byID("plan-token-field").hidden = mode === "none";
}

function openPlan(source, addType) {
  if (!canEditPlans()) return;
  editingPlan = source?.plan || null;
  planForm.reset();
  notice(byID("plan-error"));
  byID("plan-title").textContent = editingPlan ? t("编辑采集源") : t("添加采集源");
  planForm.elements.name.value = source?.name || "";
  planForm.elements.display_type.value = editingPlan?.display_type || addType || "quota";
  planForm.elements.url.value = editingPlan?.url || "";
  planForm.elements.method.value = editingPlan?.method || "GET";
  planForm.elements.body.value = editingPlan?.body || "";
  planForm.elements.auth_mode.value = editingPlan?.auth_mode || "bearer";
  planForm.elements.auth_name.value = editingPlan?.auth_name || "";
  planForm.elements.token.value = "";
  planForm.elements.token.placeholder = source?.has_token ? t("已设置，留空保留") : t("可选");
  byID("plan-windows").replaceChildren();
  const windows = editingPlan?.windows?.length ? editingPlan.windows : [{}];
  for (const window of windows) addPlanWindow(window);
  byID("plan-balances").replaceChildren();
  const balances = editingPlan?.balances?.length ? editingPlan.balances : [{}];
  for (const balance of balances) addPlanBalance(balance);
  updatePlanForm();
  planDialog.showModal();
}

function planData() {
  const displayType = planForm.elements.display_type.value;
  const windows = [...byID("plan-windows").children].map(row => ({
    label: row.querySelector(".plan-window-label").value.trim(),
    value_type: row.querySelector(".plan-window-type").value,
    value_path: row.querySelector(".plan-window-path").value.trim(),
    limit_path: row.querySelector(".plan-window-limit").value.trim(),
    reset_path: row.querySelector(".plan-window-reset").value.trim(),
  }));
  const balances = [...byID("plan-balances").children].map(row => ({
    label: row.querySelector(".plan-balance-label").value.trim(),
    value_path: row.querySelector(".plan-balance-path").value.trim(),
    currency: row.querySelector(".plan-balance-currency").value.trim(),
    currency_path: row.querySelector(".plan-balance-currency-path").value.trim(),
  }));
  return {
    id: editingPlan?.id || "",
    name: planForm.elements.name.value.trim(),
    url: planForm.elements.url.value.trim(),
    method: planForm.elements.method.value,
    body: planForm.elements.method.value === "POST" ? planForm.elements.body.value.trim() : "",
    auth_mode: planForm.elements.auth_mode.value,
    auth_name: planForm.elements.auth_name.value.trim(),
    display_type: displayType,
    windows: displayType === "quota" ? windows : [],
    balances: displayType === "balance" ? balances : [],
  };
}

async function savePlan(event) {
  event.preventDefault();
  if (settingsBusy) return;
  notice(byID("plan-error"));
  const payload = { plan: planData() };
  if (planForm.elements.auth_mode.value !== "none" && planForm.elements.token.value.trim()) {
    payload.token = planForm.elements.token.value.trim();
  }
  setSettingsBusy(true);
  byID("save-plan").disabled = true;
  try {
    const result = await writeSettings("/api/plans", editingPlan ? "PUT" : "POST", payload);
    planDialog.close();
    activePane = "sources";
    renderSettings(await request("/api/settings"), result.id);
    loadStatus(true);
  } catch (error) {
    notice(byID("plan-error"), error.message);
  } finally {
    byID("save-plan").disabled = false;
    setSettingsBusy(false);
  }
}

async function removePlan(source) {
  if (!canEditPlans() || !window.confirm(t("删除“{name}”及其本地设置？", {name: source.name}))) return;
  setSettingsBusy(true);
  try {
    await writeSettings("/api/plans", "DELETE", { plan: { id: source.plan.id } });
    activePane = "sources";
    renderSettings(await request("/api/settings"));
    loadStatus(true);
  } catch (error) {
    notice(byID("settings-error"), error.message);
  } finally {
    setSettingsBusy(false);
  }
}

for (const tab of settingsTabs) {
  tab.addEventListener("click", () => selectPane(tab.dataset.pane));
}
refreshButton.addEventListener("click", () => loadStatus(true));
byID("settings").addEventListener("click", () => openSettings());
settingsForm.addEventListener("submit", saveSettings);
reloadButton.addEventListener("click", reloadDefinitions);
byID("add-plan").addEventListener("click", () => openPlan());
byID("add-window").addEventListener("click", () => addPlanWindow());
byID("add-balance").addEventListener("click", () => addPlanBalance());
planForm.elements.method.addEventListener("change", updatePlanForm);
planForm.elements.auth_mode.addEventListener("change", updatePlanForm);
planForm.elements.display_type.addEventListener("change", updatePlanForm);
planForm.addEventListener("submit", savePlan);
byID("close-plan").addEventListener("click", () => { if (!settingsBusy) planDialog.close(); });
byID("cancel-plan").addEventListener("click", () => { if (!settingsBusy) planDialog.close(); });
planDialog.addEventListener("cancel", event => { if (settingsBusy) event.preventDefault(); });
byID("close-settings").addEventListener("click", () => settingsDialog.close());
byID("cancel-settings").addEventListener("click", () => settingsDialog.close());
settingsDialog.addEventListener("close", () => {
  fields = [];
  newAccounts = [];
  byID("source-list").replaceChildren();
  scheduleRefresh();
});
settingsDialog.addEventListener("cancel", event => {
  if (settingsBusy) event.preventDefault();
});
byID("close-details").addEventListener("click", () => detailsDialog.close());

loadStatus();
