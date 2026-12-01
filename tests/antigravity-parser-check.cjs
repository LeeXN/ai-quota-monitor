const assert = require("node:assert/strict");
require("../internal/bridge/extension/agy-parser.js");

const screenshot = `Models & Usage
Manage your model quota and credits.
Plan
Your plan: Google AI Pro
Gemini Models
Weekly Limit Remaining
100%
Five Hour Limit Remaining
100%
Claude and GPT models
Weekly Limit Remaining
You have hit your weekly limit, it refreshes in 3 days, 20 hours. If on a supported paid plan, you can use AI credits in the interim or upgrade to a higher tier.
0%
Five Hour Limit Remaining
You have hit your weekly limit, the 5-hour limit does not currently apply. Your weekly limit will fully refresh in 3 days, 20 hours.`;
const result = globalThis.AGYQuotaParser.parse(screenshot);
assert.equal(result.plan, "Google AI Pro");
assert.deepEqual(result.windows, [
  {group:"Gemini Models", period:"weekly", remaining_pct:100, reset_after_sec:0},
  {group:"Gemini Models", period:"five_hour", remaining_pct:100, reset_after_sec:0},
  {group:"Claude and GPT models", period:"weekly", remaining_pct:0, reset_after_sec:3*86400+20*3600},
  {group:"Claude and GPT models", period:"five_hour", not_applicable:true, reset_after_sec:0},
]);
assert.equal(globalThis.AGYQuotaParser.parse("Gemini Models\nWeekly Limit Remaining\n42%"), null);
assert.equal(globalThis.AGYQuotaParser.parse("Models & Usage\nGemini Models\nWeekly Limit Remaining\nLoading"), null);
const inline = globalThis.AGYQuotaParser.parse("Models & Usage\nGemini Models\nWeekly Limit Remaining 45%\nFive Hour Limit Remaining\nUnavailable");
assert.deepEqual(inline.windows, [{group:"Gemini Models", period:"weekly", remaining_pct:45, reset_after_sec:0}]);
console.log("Antigravity panel parser: remaining quotas, exhausted weekly limit, inactive five-hour window, and missing data passed");
