package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strings"
)

// PlanDefinition describes an HTTP collector created in the settings UI.
// Credentials are stored separately in ProviderSettings.
type PlanDefinition struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	URL         string        `json:"url"`
	Method      string        `json:"method"`
	Body        string        `json:"body,omitempty"`
	AuthMode    string        `json:"auth_mode"`
	AuthName    string        `json:"auth_name,omitempty"`
	DisplayType string        `json:"display_type,omitempty"`
	Windows     []PlanWindow  `json:"windows"`
	Balances    []PlanBalance `json:"balances,omitempty"`
}

type PlanBalance struct {
	Label        string `json:"label"`
	ValuePath    string `json:"value_path"`
	Currency     string `json:"currency,omitempty"`
	CurrencyPath string `json:"currency_path,omitempty"`
}

type PlanWindow struct {
	Label     string `json:"label"`
	ValueType string `json:"value_type"`
	ValuePath string `json:"value_path"`
	LimitPath string `json:"limit_path,omitempty"`
	ResetPath string `json:"reset_path,omitempty"`
}

func (p PlanDefinition) Validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("请填写采集源名称")
	}
	u, err := url.Parse(strings.TrimSpace(p.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("请填写有效的 HTTP 或 HTTPS 用量接口地址，凭证请填写在 Token 栏")
	}
	if p.Method != "GET" && p.Method != "POST" {
		return fmt.Errorf("请求方式须为 GET 或 POST")
	}
	if p.Body != "" && !json.Valid([]byte(p.Body)) {
		return fmt.Errorf("请求正文须为有效的 JSON")
	}
	switch p.AuthMode {
	case "bearer", "none":
	case "header", "query":
		if strings.TrimSpace(p.AuthName) == "" {
			return fmt.Errorf("请填写认证请求头或查询参数名称")
		}
	default:
		return fmt.Errorf("请选择认证方式")
	}
	if p.DisplayType != "" && p.DisplayType != "quota" && p.DisplayType != "balance" {
		return fmt.Errorf("请选择采集类型")
	}
	if p.DisplayType == "balance" {
		if len(p.Balances) == 0 {
			return fmt.Errorf("请至少添加一个余额字段")
		}
		for _, b := range p.Balances {
			if strings.TrimSpace(b.Label) == "" || strings.TrimSpace(b.ValuePath) == "" {
				return fmt.Errorf("请填写余额名称和数值字段路径")
			}
		}
		return nil
	}
	if len(p.Windows) == 0 {
		return fmt.Errorf("请至少添加一个额度字段")
	}
	for _, w := range p.Windows {
		if strings.TrimSpace(w.Label) == "" || strings.TrimSpace(w.ValuePath) == "" {
			return fmt.Errorf("请填写额度名称和数值字段路径")
		}
		switch w.ValueType {
		case "remaining_pct", "used_pct", "remaining_fraction", "used_fraction":
		case "used", "remaining":
			if strings.TrimSpace(w.LimitPath) == "" {
				return fmt.Errorf("%s 需要填写总量字段路径", w.Label)
			}
		default:
			return fmt.Errorf("%s 的额度数值类型无效", w.Label)
		}
	}
	return nil
}

func (p PlanDefinition) Provider() ProviderConfig {
	pc := ProviderConfig{
		ID: p.ID, Name: p.Name, Type: "http_json", ManagedPlan: &p, DisplayType: p.DisplayType,
		Auth: AuthConfig{Mode: p.AuthMode},
		HTTP: &HTTPProviderConfig{Method: p.Method, URL: p.URL, Body: p.Body},
	}
	if p.AuthMode == "header" {
		pc.Auth.HeaderName = p.AuthName
	} else if p.AuthMode == "query" {
		pc.Auth.QueryParam = p.AuthName
	}
	if p.DisplayType == "balance" {
		for _, balance := range p.Balances {
			pc.HTTP.Extras = append(pc.HTTP.Extras, ExtraMapping{
				Label: balance.Label, Path: balance.ValuePath,
				Currency: balance.Currency, CurrencyPath: balance.CurrencyPath,
			})
		}
		return pc
	}
	for i, w := range p.Windows {
		mapping := WindowMapping{ID: fmt.Sprintf("window-%d", i+1), Label: w.Label, ResetAtPath: w.ResetPath}
		switch w.ValueType {
		case "remaining_pct":
			mapping.RemainingPctPath = w.ValuePath
		case "used_pct":
			mapping.UsedPctPath = w.ValuePath
		case "remaining_fraction":
			mapping.RemainingFractionPath = w.ValuePath
		case "used_fraction":
			mapping.UsedFractionPath = w.ValuePath
		case "used":
			mapping.UsedPath, mapping.LimitPath = w.ValuePath, w.LimitPath
		case "remaining":
			mapping.RemainingPath, mapping.LimitPath = w.ValuePath, w.LimitPath
		}
		pc.HTTP.Windows = append(pc.HTTP.Windows, mapping)
	}
	return pc
}

// Only hide the exact, untouched sample definitions shipped by older versions.
var legacyExamples = func() []ProviderConfig {
	var cfg Config
	_ = json.Unmarshal([]byte(`{"providers":[
		{"id":"volcengine-coding-plan","name":"火山方舟 Coding Plan (示例模板)","type":"http_json","category":"Volcengine","enabled":false,"link_url":"https://console.volcengine.com/ark","auth":{"mode":"bearer","token_env":"VOLC_CODING_TOKEN"},"http":{"method":"GET","url":"https://ark.cn-beijing.volces.com/api/coding/v1/usage","plan_path":"data.plan_name","windows":[{"id":"5h","label":"5 小时滚动窗口","used_pct_path":"data.five_hour.used_percent","reset_at_path":"data.five_hour.reset_at"},{"id":"weekly","label":"每周额度","used_pct_path":"data.weekly.used_percent","reset_at_path":"data.weekly.reset_at"},{"id":"monthly","label":"每月总额度","used_pct_path":"data.monthly.used_percent","reset_at_path":"data.monthly.reset_at"}]}},
		{"id":"opencode-go","name":"OpenCode Go (示例模板)","type":"http_json","category":"OpenCode","enabled":false,"link_url":"https://opencode.ai/","auth":{"mode":"bearer","token_env":"OPENCODE_GO_TOKEN","cred_file":"~/.config/ai-quota/opencode.json","cred_json_paths":["access_token","token","api_key"]},"http":{"method":"GET","url":"https://api.opencode.ai/v1/subscription/usage","plan_path":"plan","windows":[{"id":"monthly","label":"订阅周期额度","used_path":"used","limit_path":"limit","unit":"credits","reset_at_path":"reset_at"}]}},
		{"id":"custom-script-example","name":"自定义脚本示例 (Command 驱动)","type":"command","category":"Custom","enabled":false,"command":{"bin":"python3","args":["~/.config/ai-quota-monitor/plugins/volc_ark_quota.py"],"parse_mode":"normalized"}}
	]}`), &cfg)
	return cfg.Providers
}()

func isLegacyExample(p ProviderConfig) bool {
	for _, example := range legacyExamples {
		if reflect.DeepEqual(p, example) {
			return true
		}
	}
	return false
}
