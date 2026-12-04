// Package i18n holds the shared application translations.
package i18n

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"ai-quota-monitor/internal/model"
)

//go:embed en.json
var englishJSON []byte

var english = func() map[string]string {
	var catalog map[string]string
	if err := json.Unmarshal(englishJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog
}()

// CatalogJSON returns the catalog used by the local web interface.
func CatalogJSON() []byte { return englishJSON }

// Catalog returns the English catalog for the Linux widget.
func Catalog() map[string]string { return english }

func Text(language, text string) string {
	if language == "en" {
		if translated, ok := english[text]; ok {
			return translated
		}
	}
	return text
}

func Format(language, format string, args ...any) string {
	return fmt.Sprintf(Text(language, format), args...)
}

type messageRule struct {
	pattern *regexp.Regexp
	result  string
}

var messageRules = func() []messageRule {
	patterns := [][2]string{
		{`^未找到 Codex OAuth 凭证（请先运行 codex login，或检查 (.+)）: (.*)$`, `Codex OAuth credentials not found. Run codex login or check $1: $2`},
		{`^请求 chatgpt\.com 失败（请检查网络/代理）: (.*)$`, `Could not reach chatgpt.com. Check the network and proxy: $1`},
		{`^HTTP (\d+)：Codex OAuth Token 已失效或无权限，请重新运行 codex login$`, `HTTP $1: Codex OAuth token expired or lacks permission. Run codex login again.`},
		{`^解析 Codex 用量响应失败: (.*)$`, `Could not parse the Codex usage response: $1`},
		{`^数据上次同步于 (.+)；请打开对应的 Gemini 浏览器页面以更新。$`, `Last synced at $1. Open the corresponding Gemini browser page to update.`},
		{`^数据上次同步于 (.+)；请重新打开该账号的 Models & Usage。$`, `Last synced at $1. Reopen Models & Usage for this account.`},
		{`^未找到 Antigravity OAuth 凭证（可在配置中指定 cred_file 或设置 ANTIGRAVITY_OAUTH_TOKEN）: (.*)$`, `Antigravity OAuth credentials not found. Set cred_file or ANTIGRAVITY_OAUTH_TOKEN: $1`},
		{`^HTTP (\d+)：Antigravity OAuth Token 已过期或无权限，请重新登录 Antigravity IDE / CLI$`, `HTTP $1: Antigravity OAuth token expired or lacks permission. Sign in again.`},
		{`^Antigravity 配额查询失败: (.*)$`, `Antigravity quota request failed: $1`},
		{`^解析 Antigravity 响应失败: (.*)$`, `Could not parse the Antigravity response: $1`},
		{`^未找到 Claude Code OAuth 凭证（请先登录 claude 或检查 (.+)）: (.*)$`, `Claude Code OAuth credentials not found. Sign in or check $1: $2`},
		{`^请求 Anthropic OAuth Usage 接口失败: (.*)$`, `Anthropic usage request failed: $1`},
		{`^HTTP (\d+)：Claude OAuth Token 已失效或无权限$`, `HTTP $1: Claude OAuth token expired or lacks permission.`},
		{`^解析 Claude 响应失败: (.*)$`, `Could not parse the Claude response: $1`},
		{`^未找到 Gemini OAuth 凭证（(.+)）。注：个人 AI Pro/Ultra 账号配额请通过 Antigravity 监控；Code Assist 订阅请先登录 gemini CLI$`, `Gemini OAuth credentials not found ($1). Use Antigravity for AI Pro/Ultra or sign in to Gemini CLI for Code Assist.`},
		{`^请求 Google Cloud Code API 失败: (.*)$`, `Google Cloud Code API request failed: $1`},
		{`^HTTP (\d+)：Gemini OAuth Token 已过期或账号非 Code Assist 订阅（请重新运行 gemini 登录或改用 Antigravity 卡片）$`, `HTTP $1: Gemini token expired or the account has no Code Assist subscription.`},
		{`^解析 Gemini 配额响应失败: (.*)$`, `Could not parse the Gemini quota response: $1`},
		{`^未读取到认证凭证（检查 auth\.token_env / auth\.cred_file）: (.*)$`, `Credentials unavailable. Check auth.token_env and auth.cred_file: $1`},
		{`^HTTP 请求失败: (.*)$`, `HTTP request failed: $1`},
		{`^HTTP (\d+)：认证失败或 Token 已过期$`, `HTTP $1: Authentication failed or the token expired.`},
		{`^响应不是合法 JSON: (.*)$`, `The response is not valid JSON: $1`},
		{`^执行命令失败: (.*)$`, `Command failed: $1`},
		{`^命令输出不是合法 JSON: (.*)$`, `Command output is not valid JSON: $1`},
		{`^解析命令标准 JSON 输出失败: (.*)$`, `Could not parse the command output: $1`},
		{`^无法读取浏览器账号: (.*)$`, `Could not read browser accounts: $1`},
		{`^无法读取采集定义: (.*)$`, `Could not read collector definitions: $1`},
		{`^无法保存采集源: (.*)$`, `Could not save source: $1`},
		{`^无法保存设置: (.*)$`, `Could not save settings: $1`},
		{`^注册 (.+) 浏览器连接器: (.*)$`, `Could not register the $1 browser connector: $2`},
		{`^读取浏览器连接器清单失败: (.*)$`, `Could not read the browser connector manifest: $1`},
		{`^创建浏览器连接器目录 (.+) 失败: (.*)$`, `Could not create browser connector directory $1: $2`},
		{`^写入浏览器连接器清单 (.+) 失败: (.*)$`, `Could not write browser connector manifest $1: $2`},
		{`^无法定位用户配置目录: (.*)$`, `Could not locate the user configuration directory: $1`},
		{`^当前系统 (.+) 暂不支持自动注册 Gemini 浏览器连接器$`, `Automatic Gemini browser connector registration is not supported on $1.`},
		{`^采集源 (.+) 已不存在，请重新读取采集定义$`, `Source $1 no longer exists. Reload the definitions.`},
		{`^(.+) 的显示名称不能为空$`, `The display name for $1 cannot be empty.`},
		{`^(.+) 的代理地址无效$`, `The proxy address for $1 is invalid.`},
		{`^(.+) 需要填写总量字段路径$`, `Enter a limit field path for $1.`},
		{`^(.+) 的额度数值类型无效$`, `The quota value type for $1 is invalid.`},
	}
	out := make([]messageRule, 0, len(patterns))
	for _, pair := range patterns {
		out = append(out, messageRule{regexp.MustCompile(pair[0]), pair[1]})
	}
	return out
}()

// Message translates application-generated messages while preserving details
// returned by the operating system, user commands, and remote services.
func Message(language, value string) string {
	if language != "en" || value == "" {
		return value
	}
	if result, ok := english[value]; ok {
		return result
	}
	for _, rule := range messageRules {
		if rule.pattern.MatchString(value) {
			return rule.pattern.ReplaceAllString(value, rule.result)
		}
	}
	return value
}

var browserLabel = strings.NewReplacer(
	"浏览器 ", "Browser ",
	" · 账号槽位 ", " · Account slot ",
	" · 账号 ", " · Account ",
	"（切换登录后请重新确认）", " (reconfirm after switching accounts)",
	"（槽位 ", " (slot ",
	"）", ")",
)

func BrowserAccount(language, value string) string {
	if language != "en" {
		return value
	}
	if strings.HasPrefix(value, "浏览器 ") || strings.Contains(value, " · 浏览器 ") {
		return browserLabel.Replace(value)
	}
	return value
}

func SourceName(language, value, kind string) string {
	kind = strings.ToLower(kind)
	if language == "en" && strings.HasSuffix(value, " · 新账号") {
		base := strings.TrimSuffix(value, " · 新账号")
		switch {
		case kind == "gemini_desktop" && base == "Google Gemini 桌面版",
			(kind == "antigravity" || kind == "google_antigravity") && base == "Google Antigravity",
			(kind == "openai_codex" || kind == "codex") && base == "OpenAI GPT Codex",
			(kind == "claude_code" || kind == "claude") && base == "Anthropic Claude Code":
			return SourceName(language, base, kind) + Text(language, " · 新账号")
		}
	}
	if kind == "gemini_desktop" && value == "Google Gemini 桌面版" {
		return Text(language, value)
	}
	return value
}

var windowPatterns = []messageRule{
	{regexp.MustCompile(`^每周额度 \((\d+)d\)$`), `Weekly quota (${1}d)`},
	{regexp.MustCompile(`^会话窗口 \((\d+)h\)$`), `Session (${1}h)`},
	{regexp.MustCompile(`^短周期窗口 \((\d+)m\)$`), `Short window (${1}m)`},
	{regexp.MustCompile(`^(.*) \(5h 刷新\)$`), `$1 (5h reset)`},
}

func windowLabel(language, label string) string {
	if language != "en" {
		return label
	}
	if translated, ok := english[label]; ok {
		return translated
	}
	for _, suffix := range []string{" · 每周额度", " · 5 小时额度"} {
		if strings.HasSuffix(label, suffix) {
			return strings.TrimSuffix(label, suffix) + " · " + Text(language, strings.TrimPrefix(suffix, " · "))
		}
	}
	for _, rule := range windowPatterns {
		if rule.pattern.MatchString(label) {
			return rule.pattern.ReplaceAllString(label, rule.result)
		}
	}
	return label
}

// Snapshot copies slices before translating app-owned text so cached data and
// caller-defined HTTP/command field labels are preserved.
func Snapshot(language string, snapshot model.QuotaSnapshot) model.QuotaSnapshot {
	if language != "en" {
		return snapshot
	}
	snapshot.Name = SourceName(language, snapshot.Name, snapshot.Type)
	snapshot.Message = Message(language, snapshot.Message)
	if strings.HasPrefix(snapshot.Endpoint, "browser:") {
		snapshot.Account = BrowserAccount(language, snapshot.Account)
	}
	kind := strings.ToLower(snapshot.Type)
	if kind == "http_json" || kind == "http" || kind == "generic_http" || kind == "command" || kind == "cmd" || kind == "script" {
		return snapshot
	}
	snapshot.Plan = Text(language, snapshot.Plan)
	if snapshot.Windows != nil {
		snapshot.Windows = append(make([]model.QuotaWindow, 0, len(snapshot.Windows)), snapshot.Windows...)
	}
	for i := range snapshot.Windows {
		snapshot.Windows[i].Label = windowLabel(language, snapshot.Windows[i].Label)
	}
	if snapshot.Extras != nil {
		snapshot.Extras = append(make([]model.ExtraMetric, 0, len(snapshot.Extras)), snapshot.Extras...)
	}
	for i := range snapshot.Extras {
		extra := &snapshot.Extras[i]
		extra.Label = windowLabel(language, extra.Label)
		extra.Value = Text(language, extra.Value)
		if strings.HasSuffix(extra.Value, " 次可用") {
			extra.Value = strings.TrimSuffix(extra.Value, " 次可用") + " available"
		}
	}
	return snapshot
}
