package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/jsonpath"
	"ai-quota-monitor/internal/model"
)

func fetchGenericHTTP(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64) model.QuotaSnapshot {
	if pc.HTTP == nil || strings.TrimSpace(pc.HTTP.URL) == "" {
		return model.QuotaSnapshot{
			Status:  model.StatusError,
			Message: "http_json provider 缺少 http.url 配置",
		}
	}

	hc := pc.HTTP
	endpoint := cred.ExpandEnvString(strings.TrimSpace(hc.URL))
	method := strings.ToUpper(strings.TrimSpace(hc.Method))
	if method == "" {
		method = http.MethodGet
	}

	// Resolve optional authentication
	authMode := strings.ToLower(strings.TrimSpace(pc.Auth.Mode))
	if authMode == "" {
		authMode = "bearer"
	}
	var token string
	if authMode != "none" {
		t, err := pc.Auth.ResolveToken(pc.Auth.CredFile, pc.Auth.CredJSONPaths...)
		if err != nil {
			return model.QuotaSnapshot{
				Status:   model.StatusUnavailable,
				Endpoint: endpoint,
				Message:  fmt.Sprintf("未读取到认证凭证（检查 auth.token_env / auth.cred_file）: %v", err),
			}
		}
		token = t
	}

	var bodyReader io.Reader
	if strings.TrimSpace(hc.Body) != "" {
		bodyReader = strings.NewReader(cred.ExpandEnvString(hc.Body))
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return model.QuotaSnapshot{Status: model.StatusError, Endpoint: endpoint, Message: err.Error()}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ai-quota-monitor/1.0")
	if hc.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	if authMode == "query" && token != "" {
		param := strings.TrimSpace(pc.Auth.QueryParam)
		if param == "" {
			param = "api_key"
		}
		query := req.URL.Query()
		query.Set(param, token)
		req.URL.RawQuery = query.Encode()
	}

	if token != "" && (authMode == "bearer" || authMode == "header") {
		headerName := strings.TrimSpace(pc.Auth.HeaderName)
		if headerName == "" {
			headerName = "Authorization"
		}
		prefix := pc.Auth.HeaderPrefix
		if authMode == "bearer" && prefix == "" && strings.EqualFold(headerName, "Authorization") {
			prefix = "Bearer "
		}
		req.Header.Set(headerName, prefix+token)
	}

	for k, v := range hc.Headers {
		// An additional account's explicit credential must not be overwritten by
		// an Authorization header inherited from the source definition.
		if pc.IsAccount && token != "" && (authMode == "bearer" || authMode == "header") {
			header := strings.TrimSpace(pc.Auth.HeaderName)
			if header == "" {
				header = "Authorization"
			}
			if strings.EqualFold(k, header) {
				continue
			}
		}
		req.Header.Set(k, cred.ExpandEnvString(v))
	}

	resp, err := client.Do(req)
	if err != nil {
		if requestErr, ok := err.(*url.Error); ok {
			err = requestErr.Err
		}
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP 请求失败: %v", err),
		}
	}
	defer resp.Body.Close()

	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d：认证失败或 Token 已过期", resp.StatusCode),
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawBody))),
		}
	}

	var doc any
	if !json.Valid(rawBody) {
		return model.QuotaSnapshot{Status: model.StatusError, Endpoint: endpoint, Message: "响应不是合法 JSON"}
	}
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("响应不是合法 JSON: %v", err),
		}
	}

	return applyHTTPMappings(doc, hc, endpoint, warnBelowPct)
}

func applyHTTPMappings(doc any, hc *config.HTTPProviderConfig, endpoint string, warnBelowPct float64) model.QuotaSnapshot {
	snap := model.QuotaSnapshot{
		Endpoint:    endpoint,
		RawResponse: doc,
	}

	if hc.PlanPath != "" {
		if plan, ok := jsonpath.GetString(doc, hc.PlanPath); ok {
			snap.Plan = plan
		}
	}

	// 1. Static window mappings
	for idx, wm := range hc.Windows {
		if w, ok := extractMappedWindow(doc, wm, idx); ok {
			snap.Windows = append(snap.Windows, w)
		}
	}

	// 2. Dynamic array or map window mappings
	if hc.ArrayWindows != nil && strings.TrimSpace(hc.ArrayWindows.Path) != "" {
		if container, ok := jsonpath.Get(doc, hc.ArrayWindows.Path); ok {
			snap.Windows = append(snap.Windows, extractArrayWindows(container, hc.ArrayWindows)...)
		}
	}

	// 3. Extra metrics
	for _, em := range hc.Extras {
		if val, ok := jsonpath.GetString(doc, em.Path); ok && strings.TrimSpace(val) != "" {
			currency := em.Currency
			if em.CurrencyPath != "" {
				if unit, ok := jsonpath.GetString(doc, em.CurrencyPath); ok && strings.TrimSpace(unit) != "" {
					currency = unit
				}
			}
			if currency != "" {
				val += " " + currency
			}
			snap.Extras = append(snap.Extras, model.ExtraMetric{
				Label: em.Label,
				Value: val + em.Suffix,
			})
		}
	}

	if len(snap.Windows) == 0 && len(snap.Extras) == 0 {
		snap.Status = model.StatusUnavailable
		snap.Message = "接口返回成功，但按配置的 JSONPath 未匹配到任何配额字段（可点击“原始 JSON”核对路径）"
	} else {
		snap.Status = model.DeriveStatus(snap.Windows, warnBelowPct)
	}
	return snap
}

func extractMappedWindow(doc any, wm config.WindowMapping, idx int) (model.QuotaWindow, bool) {
	scale := wm.Scale
	if scale == 0 {
		scale = 1
	}

	var usedPct, remPct float64
	var usedAbs, limitAbs *float64
	matched := false

	if wm.UsedPctPath != "" {
		if v, ok := jsonpath.GetFloat(doc, wm.UsedPctPath); ok {
			usedPct = model.ClampPct(v * scale)
			remPct = model.ClampPct(100 - usedPct)
			matched = true
		}
	} else if wm.RemainingPctPath != "" {
		if v, ok := jsonpath.GetFloat(doc, wm.RemainingPctPath); ok {
			remPct = model.ClampPct(v * scale)
			usedPct = model.ClampPct(100 - remPct)
			matched = true
		}
	} else if wm.UsedFractionPath != "" {
		if v, ok := jsonpath.GetFloat(doc, wm.UsedFractionPath); ok {
			usedPct = model.ClampPct(v * 100 * scale)
			remPct = model.ClampPct(100 - usedPct)
			matched = true
		}
	} else if wm.RemainingFractionPath != "" {
		if v, ok := jsonpath.GetFloat(doc, wm.RemainingFractionPath); ok {
			remPct = model.ClampPct(v * 100 * scale)
			usedPct = model.ClampPct(100 - remPct)
			matched = true
		}
	} else if wm.LimitPath != "" {
		lim, okLim := jsonpath.GetFloat(doc, wm.LimitPath)
		if okLim && lim > 0 {
			lVal := lim * scale
			limitAbs = &lVal
			if wm.UsedPath != "" {
				if u, okU := jsonpath.GetFloat(doc, wm.UsedPath); okU {
					uVal := u * scale
					usedAbs = &uVal
					usedPct = model.ClampPct((uVal / lVal) * 100)
					remPct = model.ClampPct(100 - usedPct)
					matched = true
				}
			} else if wm.RemainingPath != "" {
				if r, okR := jsonpath.GetFloat(doc, wm.RemainingPath); okR {
					rVal := r * scale
					uVal := lVal - rVal
					if uVal < 0 {
						uVal = 0
					}
					usedAbs = &uVal
					remPct = model.ClampPct((rVal / lVal) * 100)
					usedPct = model.ClampPct(100 - remPct)
					matched = true
				}
			}
		}
	}

	if !matched {
		return model.QuotaWindow{}, false
	}

	var resetsAt *time.Time
	var resetAfter int64
	if wm.ResetAtPath != "" {
		if v, ok := jsonpath.Get(doc, wm.ResetAtPath); ok {
			resetsAt = parseTimeFlexible(v)
		}
	}
	if wm.ResetAfterSecondsPath != "" {
		if sec, ok := jsonpath.GetInt64(doc, wm.ResetAfterSecondsPath); ok && sec > 0 {
			resetAfter = sec
			if resetsAt == nil {
				t := time.Now().UTC().Add(time.Duration(sec) * time.Second)
				resetsAt = &t
			}
		}
	}

	id := wm.ID
	if id == "" {
		id = fmt.Sprintf("win-%d", idx+1)
	}
	label := wm.Label
	if label == "" {
		label = id
	}

	return model.QuotaWindow{
		ID:            id,
		Label:         label,
		Model:         wm.Model,
		UsedPct:       usedPct,
		RemainingPct:  remPct,
		Used:          usedAbs,
		Limit:         limitAbs,
		Unit:          wm.Unit,
		WindowSeconds: wm.WindowSeconds,
		ResetsAt:      resetsAt,
		ResetAfterSec: resetAfter,
	}, true
}

func extractArrayWindows(container any, aw *config.ArrayWindowMap) []model.QuotaWindow {
	type entry struct {
		key string
		val any
	}
	var items []entry
	switch c := container.(type) {
	case []any:
		for i, item := range c {
			items = append(items, entry{key: fmt.Sprintf("%d", i), val: item})
		}
	case map[string]any:
		var keys []string
		for k := range c {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			items = append(items, entry{key: k, val: c[k]})
		}
	}

	var out []model.QuotaWindow
	for idx, item := range items {
		label := item.key
		if aw.LabelPath != "" {
			if s, ok := jsonpath.GetString(item.val, aw.LabelPath); ok && s != "" {
				label = s
			}
		}
		modelName := ""
		if aw.ModelPath != "" {
			if s, ok := jsonpath.GetString(item.val, aw.ModelPath); ok {
				modelName = s
			}
		}
		wm := config.WindowMapping{
			ID:                    fmt.Sprintf("arr-%d", idx),
			Label:                 label,
			Model:                 modelName,
			UsedPctPath:           aw.UsedPctPath,
			RemainingPctPath:      aw.RemainingPctPath,
			RemainingFractionPath: aw.RemainingFractionPath,
			UsedPath:              aw.UsedPath,
			LimitPath:             aw.LimitPath,
			Unit:                  aw.Unit,
			ResetAtPath:           aw.ResetAtPath,
			ResetAfterSecondsPath: aw.ResetAfterSecondsPath,
		}
		if w, ok := extractMappedWindow(item.val, wm, idx); ok {
			out = append(out, w)
		}
	}
	return out
}
