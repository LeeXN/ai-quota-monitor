# AI Quota Monitor · AI 额度监控

[English](README.md) · 简体中文

在 Windows 11 桌面上查看各个 AI 账号的订阅剩余额度和 API 可用余额。点击账号名称可以切换账号，点击额度行可以查看模型明细和重置时间。

| 深色挂件 | 浅色挂件 |
| --- | --- |
| ![深色挂件按账号展示剩余额度](docs/screenshots/widget-dark.png) | ![浅色挂件已切换到第二个 Gemini 演示账号](docs/screenshots/widget-light.png) |

两张截图均来自 Windows 实际运行的演示模式。

## 手动验证范围

维护者已手动验证 **Gemini 订阅额度、Google Antigravity（反重力）订阅额度、OpenAI Codex 订阅额度和 DeepSeek API 余额**。其他厂商均未经维护者手动测试，包括 Claude Code 和通过自定义采集源接入的其他厂商。截图中的 Claude Code 使用演示数据。

## 核心特性

- **单文件可执行程序**：`go.mod` 零第三方依赖，`CGO_ENABLED=0` 编译为单个可执行文件。Windows 可双击启动；Linux 桌面挂件另需 Python 3 和 GTK 3 相关组件。
- **Windows 桌面挂件 + 终端双模式**：
  - Windows 默认显示可拖拽、置顶的原生挂件，同一页面显示各采集源的主要剩余额度。点击来源右侧的账号可切换，点击额度行查看完整模型额度和重置时间；来源较多时可用滚轮查看。右键菜单可切换浅色外观、调整不透明度、隐藏、刷新或退出，托盘图标双击恢复。点击齿轮打开设置。新挂件采用深色和 80% 不透明度。位置、外观、透明度和账号选择会保存在配置文件旁。
  - 面板默认每 10 分钟自动刷新。在「设置 → 通用 → 自动刷新间隔」填写数值、选择分钟或秒，保存后生效。已有配置继续使用已写入的周期。浏览器连接器可独立同步网页快照；收到快照时挂件只更新浏览器数据。
  - Linux 在图形环境下可使用 GTK 3 挂件，安装 WebKit2 后可在应用内打开设置和详情。缺少相关组件时使用浏览器界面。
  - 支持 `--cli`（终端彩色进度条）与 `--json`（便于接入 Waybar / Polybar / tmux / Windows Terminal）。
- **内置采集源**：
  - **Google Gemini 桌面版**：通过 Chrome/Edge 的可选本地连接器发现该浏览器配置中已登录的 Gemini 账号，并读取各自用量；桌面版和网页使用同一 Google 账号时共享 Gemini 应用额度。连接器不读取 Gemini CLI 凭证。Gemini 返回已用比例，程序将其换算为剩余比例，与 Codex 和 Antigravity 统一。
  - **Google Antigravity**：通过已登录的 `agy -p /usage --output-format json` 只读查询，直接解析 CLI 返回的模型组及剩余额度（需要 agy 1.1.11 或更高版本）。也可以尝试通过浏览器连接器读取各网页账号已打开的 Models & Usage 面板。
  - **OpenAI GPT Codex**：自动读取 `${CODEX_HOME:-~/.codex}/auth.json`，查询 `GET https://chatgpt.com/backend-api/wham/usage` 与可选的 `.../wham/rate-limit-reset-credits`，并按 `limit_window_seconds` 动态识别 5h / 周窗口与模型专属限额（参考 [codex-reset-checker](https://github.com/doggy8088/codex-reset-checker)、[ryu-usage](https://docs.rs/ryu-usage)）。
  - **Anthropic Claude Code**：自动读取 `~/.claude/.credentials.json`，查询 `GET https://api.anthropic.com/api/oauth/usage`（参考 [CCometixLine#95](https://github.com/Haleclipse/CCometixLine/issues/95)）。
- **极高扩展性（免改代码接入任意新订阅）**：
  - **`http_json` 声明式驱动**：在 `config.jsonc` 中配置 URL、鉴权方式（Bearer / Header / Query / 本地 JSON 凭证提取 / 环境变量）及 JSONPath 字段映射，即可接入 **火山方舟 Coding Plan**、**OpenCode Go**、GitHub Copilot、Kimi、GLM 等任意 REST 接口。
  - **`command` 本地脚本驱动**：支持调用任意本机脚本或 CLI（例如需要 AKSK 签名的云厂商控制面接口），只要向 stdout 打印标准 JSON 即可无缝展示。
- **额度一览与表单设置**：首页显示各订阅的剩余额度和重置时间，原始响应可在详情中查看。桌面端可以启用采集源、填写凭证和调整刷新选项。

---

## 快速编译与启动

本地构建需要 Go 1.22 或更高版本。仓库的 GitHub Actions 构建也支持手动运行，或由 `v*` 标签触发。

### Linux / macOS 一键编译（同时产出 Linux 与 Win11 二进制）

```bash
chmod +x build.sh
./build.sh
```

### Windows 11 PowerShell 一键编译

```powershell
.\build.ps1
```

- `dist/ai-quota-monitor-gui.exe`：双击显示桌面挂件和系统托盘图标，不显示黑色控制台窗口。
- `dist/ai-quota-monitor.exe`：支持 `--cli` / `--json` / `--demo` 等命令行参数。

### 立即零配置预览桌面界面（Demo 模式）

```bash
./dist/ai-quota-monitor-linux-amd64 --demo
# 或 Windows:
.\dist\ai-quota-monitor.exe --demo
```

### 常用启动参数

| 参数 | 说明 |
| :--- | :--- |
| `--config <path>` | 指定配置文件路径（默认优先同目录 `config.jsonc`，否则使用系统配置目录） |
| `--listen 127.0.0.1:18420` | 指定本地监听地址（端口 `0` 为随机空闲端口） |
| `--cli` | 在终端打印彩色进度条后退出 |
| `--json` | 输出纯 JSON 快照（适合 Waybar / Polybar / 定时脚本） |
| `--demo` | 使用模拟数据预览桌面端 UI |
| `--no-browser` | 仅启动本地 HTTP 服务，不自动弹出桌面窗口 |
| `--init-config` | 生成默认 `config.jsonc` 模板并退出 |

---

## 界面语言

默认使用简体中文。打开挂件齿轮，进入「设置 → 通用 → Language / 语言」，选择 **English** 后点击「保存并刷新」。网页、桌面挂件和终端输出会使用所选语言。切回中文时选择「Settings → General → Language / 语言 → 简体中文」。

浏览器连接器使用浏览器的显示语言。自行填写的采集源名称、账号名称和字段标签会保持原样。也可以在 `config.jsonc` 中设置 `"language": "zh-CN"` 或 `"language": "en"`，界面中保存的个人语言设置优先生效。

## 在桌面端配置额度

1. 在挂件上点击齿轮，打开「设置 → 采集源」，启用需要的订阅。Codex 可读取本机登录信息，Antigravity 使用 agy 自身的登录状态。
2. 展开订阅行可指定凭证文件、Token 环境变量或填写手动 Token。同一采集源可点击「添加账号」，为每个账号配置独立凭证或 Gemini 浏览器账号。
3. 在「通用」中设置刷新间隔、超时、低额度提醒、主题和全局代理。代理支持 HTTP、HTTPS、SOCKS5，例如 `127.0.0.1:7890` 或 `socks5://127.0.0.1:1080`。也可以在采集源的「连接与显示选项」设置单独代理。「保存并刷新」后立即应用。监听地址和自动打开窗口选项在下次启动时生效。
4. 在「采集源 → 添加采集源」中选择「订阅额度」或「API 余额」。填写实际查询接口、认证方式和 JSON 字段路径。API 余额可填写固定币种或从响应中读取币种，首页会与订阅额度分开显示。

`config.jsonc` 定义采集源、接口地址、鉴权方式和字段映射。修改文件后，可在「设置 → 采集源」底部点击「重新读取」。给每个采集源保留一个稳定且唯一的 `id`，个人设置按该 ID 匹配。通过界面新建的采集源定义保存在设置文件中。

表单只保存改动过的个人设置。文件与采集定义放在同一目录，例如 `config.jsonc.settings.json`。旧的 JSON/JSONC 文件仍可使用，桌面和命令行都会在原配置基础上读取这些个人设置。手动填写的 Token 也会保存在此设置文件中。Windows 的凭证路径支持 `C:\\Users\\用户名\\.codex\\auth.json`、`%USERPROFILE%\\.codex\\auth.json` 及 `~/.codex/auth.json`。

### 配置 DeepSeek API 余额

进入「设置 → 采集源 → 添加采集源」，按下表填写并点击「保存」。可用金额会显示在首页「API 余额」区域。

| 表单项 | 填写内容 |
| --- | --- |
| 名称、采集类型 | `DeepSeek`，选择「API 余额」 |
| 请求方式、接口地址 | `GET`，`https://api.deepseek.com/user/balance` |
| 认证方式 | 选择「Bearer Token」，填写自己的 DeepSeek API Key |
| 余额名称 | `可用余额` |
| 金额字段路径 | `balance_infos[0].total_balance` |
| 币种字段路径 | `balance_infos[0].currency` |

上述路径读取返回数组中的第一种币种。如果账户返回多种币种，可以添加余额字段，并将金额和币种路径改为同一个数组下标。也可以在创建时留空 Token，保存后展开 DeepSeek 来源，在「Token 环境变量」填写环境变量名，例如 `DEEPSEEK_API_KEY`。直接填写的 Token 会保存在本机设置文件中。[DeepSeek 余额接口文档](https://api-docs.deepseek.com/api/get-user-balance/)

### Gemini 连接器和多账号

1. 打开「设置 → 采集源 → Google Gemini 桌面版」，点击「安装或更新浏览器连接器」。程序将连接器写入本机目录并注册当前 Windows 用户的 Chrome/Edge 原生消息宿主。
2. 在 Chrome 打开 `chrome://extensions`，或在 Edge 打开 `edge://extensions`，开启开发者模式，点击「加载已解压的扩展程序」，选择设置界面给出的连接器目录。
3. 在安装扩展的浏览器中登录与 Gemini 桌面版相同的 Google 账号并保持浏览器运行。连接器会自动检查该浏览器配置中的已登录账号，在来源卡片中显示账号邮箱和相应额度，不需要分别打开各账号的标签页。账号、额度和重置时间只传递给本机程序；Cookie 和页面令牌留在浏览器。Gemini 网页内部接口不是公开 API，可能随网页更新而改变。
4. 点击 Gemini 卡片右上角的账号切换，点击卡片主体查看详情。若网页没有暴露可识别的账号标识，界面会显示「账号槽位」：重新登录或切换 Google 账号后，请重新确认选择。超过 10 分钟未同步的快照会标记过期。

已安装 v1.2 或更早版本时，更新文件后需要在浏览器扩展管理页点一次「重新加载」。从 v1.3 起，连接器会在浏览器运行期间每分钟检查本机已准备的版本并自行加载更新。设置中可看到最近确认运行当前版本的浏览器配置数。

在采集源的「监控的浏览器账号」中勾选或取消勾选账号，点击「保存并刷新」生效；「取消」、关闭和 Esc 会放弃本次勾选。之前隐藏的账号可用「监控全部账号」一次选中。

### OpenAI Codex

先登录 Codex，再启用「OpenAI GPT Codex」。Windows 默认读取 `%USERPROFILE%\.codex\auth.json`，设置了 `CODEX_HOME` 时优先使用该目录。Codex 的额外账号需要独立的 `auth.json`。可以在新的 PowerShell 窗口中为第二个账号设置一个独立目录后运行 `codex login`，然后在新账号行填写该目录下的 `auth.json`：

```powershell
$env:CODEX_HOME = "$env:USERPROFILE\.codex-work"
codex login
```

### Google Antigravity（反重力）

Antigravity 使用官方 `agy -p /usage --output-format json` 读取当前登录账号的模型组用量；Gemini 网页用量不能直接替代此数据。Windows 可从 agy 的系统凭据元数据读取当前账号邮箱，不发送或修改凭据。CLI 目前没有为 `/usage` 提供独立账号选择参数：默认行实时读取当前登录账号。额外账号可在切换到该账号后点击「采集当前登录的 agy 账号」保存快照，或绑定由独立环境持续更新的 agy `/usage` JSON 文件。不会自动切换或覆盖 agy 登录状态；快照超过 10 分钟会标记过期。切回某个账号后可再次点击采集。无法自动识别名称的来源可在「采集源」里填写账号名称。

网页采集仍为实验功能。可在 Antigravity 采集源中安装或更新浏览器连接器，重新加载扩展后，点击浏览器工具栏的连接器图标，选择「启用 Antigravity 网页采集」并授权。随后在安装了连接器的 Chrome/Edge 中刷新各账号网页并分别打开 Models & Usage 面板，程序会按浏览器账号槽位保存面板显示的额度。网页未提供的五小时额度显示为「暂不适用」，不会当作 0%。如果网页没有暴露可验证的账号邮箱，会显示浏览器和账号槽位，切换登录后请重新确认；超过 10 分钟未更新会标记过期。该方式依赖网页面板的文字和结构，网页更新后可能需要适配；登录本身不会自动打开面板或保证后台刷新。

## 灵活扩展：通过配置文件接入更多订阅

### 方式 1：`http_json` 通用 REST 驱动（推荐，零代码）

适用于提供 HTTP JSON 用量接口的订阅。可以在「采集源」中填写，也可以在 `config.jsonc` 的 `providers` 数组中添加一项。下面的地址只用于展示配置结构，请替换成实际可用的接口与字段：

```jsonc
{
  "id": "my-coding-plan",
  "name": "我的 Coding Plan",
  "type": "http_json",
  "enabled": true,
  "auth": {
    "mode": "bearer",          // 支持 bearer | header | query | none
    "token_env": "MY_CODING_TOKEN"
  },
  "http": {
    "method": "GET",
    "url": "https://example.com/api/usage",
    "plan_path": "data.plan_name",
    "windows": [
      {
        "id": "5h",
        "label": "5 小时滚动窗口",
        "used_pct_path": "data.five_hour.used_percent",
        "reset_at_path": "data.five_hour.reset_at"
      },
      {
        "id": "weekly",
        "label": "每周额度",
        "used_pct_path": "data.weekly.used_percent",
        "reset_at_path": "data.weekly.reset_at"
      }
    ]
  }
}
```

支持的窗口数值提取字段（任选其一）：
- `used_pct_path` / `remaining_pct_path`（0–100 百分比）
- `used_fraction_path` / `remaining_fraction_path`（0–1 小数）
- `used_path` + `limit_path` 或 `remaining_path` + `limit_path`（绝对数值，自动换算百分比并显示 `used / limit unit`）
- `array_windows`：若接口返回模型数组或对象 Map（如 `buckets` / `models`），可自动批量展开全部窗口。

### 方式 2：`command` 本地脚本驱动（适合需要 AKSK 签名或本地 IPC 的平台）

例如火山引擎控制面需要 V4 签名，或某 IDE 仅暴露本地 CLI，只需写一个小脚本输出如下标准 JSON：

```json
{
  "plan": "Ark Coding Pro",
  "windows": [
    { "id": "5h", "label": "5h 窗口", "remaining_pct": 85.0, "resets_at": "2026-12-01T10:00:00Z" }
  ],
  "extras": [
    { "label": "账户余额", "value": "¥42.50" }
  ]
}
```

在 `config.jsonc` 中配置：

```jsonc
{
  "id": "volc-aksk",
  "name": "火山方舟 (AKSK 脚本)",
  "type": "command",
  "enabled": true,
  "command": {
    "bin": "python3",
    "args": ["~/.config/ai-quota-monitor/volc_ark.py"],
    "parse_mode": "normalized"
  }
}
```

内置采集定义见[示例配置](config.example.jsonc)，浏览器连接器使用的第三方资料见[第三方声明](THIRD_PARTY_NOTICES.md)。

## 注意事项

- OpenAI Codex `/wham/usage` 与 Claude Code `/api/oauth/usage` 为客户端可观测的非公开/内部端点，厂商后续可能调整字段或频率限制。
- 程序按采集定义向相应接口发送查询。凭证可来自本机登录文件、环境变量或本地配置。自定义接口和代理以用户配置为准。
