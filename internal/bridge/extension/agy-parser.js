// Read only the labels and numeric values shown in the Models & Usage panel.
(() => {
  const title = /^models\s*(?:&|and)\s*usage$/i;
  const period = /^(weekly limit remaining|five[ -]hour limit remaining)(?:\s+([\d.]+\s*%))?$/i;
  const group = /^(?:gemini models|claude and gpt models|claude models|gpt models|gemini\s+\d[\w .()\-]{0,60})$/i;
  const clean = value => String(value || "").replace(/\s+/g, " ").trim();

  function resetSeconds(text) {
    const match = text.match(/(?:refresh(?:es|ing)?|reset(?:s|ting)?)\s+(?:in|after)\s+([^.!\n]+)/i);
    if (!match) return 0;
    let total = 0, found = false;
    for (const part of match[1].matchAll(/(\d+)\s*(days?|hours?|hrs?|minutes?|mins?)/gi)) {
      const n = Number(part[1]), unit = part[2].toLowerCase();
      total += n * (unit.startsWith("day") ? 86400 : unit.startsWith("h") ? 3600 : 60);
      found = true;
    }
    return found && total <= 366 * 86400 ? total : 0;
  }

  function parse(text) {
    const lines = String(text || "").split(/\r?\n/).map(clean).filter(Boolean);
    const start = lines.findIndex(line => title.test(line));
    if (start < 0) return null;
    let activeGroup = "", plan = "";
    const windows = [], seen = new Set();
    for (let i = start + 1; i < lines.length; i++) {
      const line = lines[i];
      const planMatch = line.match(/^your plan:\s*(.{1,80})$/i);
      if (planMatch) { plan = planMatch[1].trim(); continue; }
      if (group.test(line)) { activeGroup = line; continue; }
      const match = line.match(period);
      if (!match || !activeGroup) continue;
      const type = /^weekly/i.test(match[1]) ? "weekly" : "five_hour";
      let end = i + 1;
      while (end < lines.length && !period.test(lines[end]) && !group.test(lines[end]) && !title.test(lines[end])) end++;
      const details = lines.slice(i + 1, end);
      const percentages = [match[2], ...details].filter(Boolean).map(value => String(value).match(/^\s*(\d{1,3}(?:\.\d+)?)\s*%\s*$/)).filter(Boolean);
      const inactive = /(?:does not|doesn't|does not currently|doesn't currently|not currently)\s+apply|暂不适用|不适用/i.test(details.join(" "));
      const key = `${activeGroup}|${type}`;
      if (!seen.has(key) && percentages.length === 1) {
        const value = Number(percentages[0][1]);
        if (Number.isFinite(value) && value >= 0 && value <= 100) {
          windows.push({group: activeGroup, period: type, remaining_pct: value, reset_after_sec: resetSeconds(details.join("\n"))});
          seen.add(key);
        }
      } else if (!seen.has(key) && !percentages.length && inactive) {
        windows.push({group: activeGroup, period: type, not_applicable: true, reset_after_sec: 0});
        seen.add(key);
      }
      i = end - 1;
    }
    if (!windows.some(item => Number.isFinite(item.remaining_pct))) return null;
    return {plan, windows};
  }
  globalThis.AGYQuotaParser = Object.freeze({parse, title, group, period});
})();
