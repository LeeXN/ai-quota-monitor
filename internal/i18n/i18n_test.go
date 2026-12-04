package i18n

import (
	"testing"

	"ai-quota-monitor/internal/model"
)

func TestSnapshotTranslationPreservesCustomDataAndCachedSlices(t *testing.T) {
	source := model.QuotaSnapshot{
		Type: "gemini_desktop", Name: "Google Gemini 桌面版", Plan: "Gemini 应用",
		Message: "请在设置中安装 Gemini 连接器，并在浏览器中登录 Gemini。",
		Windows: []model.QuotaWindow{{Label: "5 小时额度"}, {Label: "每周额度"}},
	}
	translated := Snapshot("en", source)
	if translated.Name != "Google Gemini Desktop" || translated.Plan != "Gemini App" ||
		translated.Windows[0].Label != "5-hour quota" || translated.Windows[1].Label != "Weekly quota" ||
		translated.Message == source.Message {
		t.Fatalf("unexpected translation: %+v", translated)
	}
	if source.Windows[0].Label != "5 小时额度" {
		t.Fatal("translation changed the cached snapshot")
	}
	custom := model.QuotaSnapshot{Type: "http_json", Name: "我的来源", Windows: []model.QuotaWindow{{Label: "每周额度"}}}
	custom = Snapshot("en", custom)
	if custom.Name != "我的来源" || custom.Windows[0].Label != "每周额度" {
		t.Fatalf("custom fields were translated: %+v", custom)
	}
}

func TestMessageTranslatesKnownErrorsAndPreservesDetails(t *testing.T) {
	if got := Message("en", "解析 Codex 用量响应失败: unexpected field"); got != "Could not parse the Codex usage response: unexpected field" {
		t.Fatal(got)
	}
	if got := Message("en", "external service: 用户返回的原文"); got != "external service: 用户返回的原文" {
		t.Fatalf("changed an unknown message: %q", got)
	}
	if got := Message("zh-CN", "账号不存在"); got != "账号不存在" {
		t.Fatal(got)
	}
}
