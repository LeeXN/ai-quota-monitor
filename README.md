# AI Quota Monitor

English · [简体中文](README.zh-CN.md)

See how much of each AI subscription you have left and how much money is available for API calls. On Windows 11, a draggable desktop widget shows the current account, model or time window, and remaining quota. Click an account to switch it, or a quota row to see the reset time and full breakdown.

| Dark widget | Light widget |
| --- | --- |
| ![Dark Windows widget showing remaining quotas by account](docs/screenshots/widget-dark.png) | ![Light Windows widget with a second Gemini account selected](docs/screenshots/widget-light.png) |

Both screenshots use demo data. In the Windows widget, right-click to change the appearance or opacity, hide the widget, or refresh now. Double-click the tray icon to bring it back.

## Manually verified providers

The maintainer has manually verified **Gemini subscription quota, Google Antigravity subscription quota, OpenAI Codex subscription quota, and DeepSeek API balance**. Other providers, including Claude Code and providers connected through custom collectors, have not been manually tested by the maintainer. The Claude Code row in the screenshots is demo data.

## Build and run

Install Go 1.22 or later. The Go application uses the standard library. On Windows, run these commands from the repository root in PowerShell.

```powershell
.\build.ps1
.\dist\ai-quota-monitor-gui.exe
```

To try the widget with sample accounts, run `.\dist\ai-quota-monitor-gui.exe --demo`. For terminal output, use `.\dist\ai-quota-monitor.exe --cli` or `--json`. On Linux, run `bash build.sh`, then run `./dist/ai-quota-monitor-linux-amd64 --demo` (or the `arm64` binary). Linux uses a browser dashboard. The native desktop widget and Chrome/Edge connector installer are Windows features.

## Configure a source

The current interface is in Chinese. Open the widget’s gear, then choose **设置 → 采集源** (Settings → Sources). Enable a source, expand its row, and choose **保存并刷新** (Save and refresh). Under **设置 → 通用** (General), you can change the refresh interval, low-quota threshold and proxy. The default refresh interval for new configurations is **10 minutes**. HTTP, HTTPS and SOCKS5 proxies are supported.

### Gemini

1. Expand **Google Gemini 桌面版** and click **安装或更新浏览器连接器**. The app prepares the extension directory and registers the local native messaging host.
2. In the Chrome or Edge profile where you use Gemini, open `chrome://extensions` or `edge://extensions`, enable Developer mode, choose **Load unpacked**, and select the directory shown by the app. When upgrading from connector v1.2 or earlier, click **Reload** once.
3. Sign in to Gemini in that browser profile. Under **监控的浏览器账号**, select the accounts to display and click **保存并刷新**. The connector discovers signed-in accounts and sends their identities and quota readings to the local app. Browser login tokens stay in the browser. Used fractions are converted to **percent remaining**.

### Google Antigravity

The default source reads the current login from Antigravity CLI (`agy` 1.1.11 or later). Sign in to `agy`, enable **Google Antigravity**, then refresh. You can inspect the same quota report with `agy -p /usage --output-format json`.

For a second CLI account, choose **添加账号** (Add account) and save. Switch accounts in `agy`, reopen the new row, and choose **采集当前登录的 agy 账号** to capture a snapshot. Alternatively, point the row at a usage JSON file updated for that account. A captured snapshot keeps its observation time.

**Web collection is experimental.** Install the same browser connector, open its toolbar popup and enable Antigravity access. Refresh each signed-in account’s Antigravity tab and open **Models & Usage**. The connector reads the displayed model groups and time windows. A five-hour window that the page marks as inapplicable is shown as such.

### OpenAI Codex

Sign in to Codex and enable **OpenAI GPT Codex**. The collector reads the local Codex login from `$CODEX_HOME/auth.json` or `~/.codex/auth.json` and queries the ChatGPT subscription usage endpoint. The default Windows path is `%USERPROFILE%\.codex\auth.json`. For a second account, choose **添加账号**, specify its own credential file or token environment variable, and save. For example, use a separate `CODEX_HOME` before running `codex login` for that account.

### DeepSeek API balance

Open **设置 → 采集源 → 添加采集源** (Add source). Enter the following values, then click **保存**. The dashboard displays the result under **API 余额** (API balance).

| Field | Value |
| --- | --- |
| Name and display type | `DeepSeek` · **API 余额** |
| Method and URL | `GET` · `https://api.deepseek.com/user/balance` |
| Authentication | **Bearer Token** · your DeepSeek API key |
| Balance label | `Available balance` |
| Amount path | `balance_infos[0].total_balance` |
| Currency path | `balance_infos[0].currency` |

The paths above select the first currency entry. If your response contains another currency, add a balance field using the corresponding index for both the amount and the currency. To use an environment variable, leave the token blank, save the source, then enter the variable name (for example, `DEEPSEEK_API_KEY`) in the source’s **Token 环境变量** field. A token entered directly in the UI is stored in the local settings file. [DeepSeek balance response](https://api-docs.deepseek.com/api/get-user-balance/)

### Other HTTP sources and JSONC definitions

For a subscription plan, choose **订阅额度** when adding a source. Enter the provider’s usage URL, method, authentication and any required JSON request body. Add one quota field per model or time window. Select whether the API returns **used** or **remaining**, and whether it uses percentages (0–100), fractions (0–1), or counts. For counts, supply the limit path as well. For example, a response of `{"weekly":{"used":30,"limit":100}}` maps to `weekly.used` and `weekly.limit` and displays **70% remaining**.

You can also define collectors in `config.jsonc`. The app first checks for a definition file next to the executable and otherwise uses the user configuration directory. The Sources page shows the active path. To add this example, insert it into the `providers` array, replace the placeholder URL and field paths, then click **重新读取** (Reload definitions).

```json
{
  "id": "my-plan",
  "name": "My coding plan",
  "type": "http_json",
  "auth": { "mode": "bearer", "token_env": "MY_PLAN_TOKEN" },
  "http": {
    "method": "GET",
    "url": "https://example.com/usage",
    "windows": [
      { "id": "weekly", "label": "Weekly", "used_path": "weekly.used", "limit_path": "weekly.limit" }
    ]
  }
}
```

Give each source a stable, unique `id`. UI-created sources, credentials and personal overrides are saved beside the definition in `config.jsonc.settings.json`. Widget position, appearance and account selection are saved in `config.jsonc.widget.json`. Keep these files on your machine. See the [sample configuration](config.example.jsonc) for the built-in source definitions.

For a provider that exposes usage through a local tool, set `type` to `command` in the definition and supply `command.bin`, `command.args` and `command.parse_mode: "normalized"`. The tool should print one JSON object, for example `{"windows":[{"id":"weekly","label":"Weekly","remaining_pct":85}]}`.

## Other launch options

| Option | Purpose |
| --- | --- |
| `--config <path>` | Use a specific JSON or JSONC definition file |
| `--init-config` | Create the default definition file and exit |
| `--no-browser` | Run the local HTTP server without opening a desktop window |
| `--listen 127.0.0.1:0` | Choose an available local port |
| `--cli` / `--json` | Print a single snapshot and exit |

Some client usage endpoints and web page formats are undocumented and can change. Implementation references include [codex-reset-checker](https://github.com/doggy8088/codex-reset-checker), [ryu-usage](https://docs.rs/ryu-usage) and [CCometixLine’s Claude usage discussion](https://github.com/Haleclipse/CCometixLine/issues/95). See [third-party notices](THIRD_PARTY_NOTICES.md) for the browser connector acknowledgements.

