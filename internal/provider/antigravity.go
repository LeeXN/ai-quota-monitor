package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/model"
)

const (
	defaultAntigravityDailyURL = "https://daily-cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels"
	defaultAntigravityProdURL  = "https://cloudcode-pa.googleapis.com/v1internal:fetchAvailableModels"
)

type antigravityModelsResp struct {
	Models  map[string]antigravityModelEntry `json:"models"`
	Buckets []geminiQuotaBucket              `json:"buckets"`
}

type antigravityModelEntry struct {
	DisplayName string                `json:"displayName"`
	Model       string                `json:"model"`
	QuotaInfo   *antigravityQuotaInfo `json:"quotaInfo"`
}

type antigravityQuotaInfo struct {
	RemainingFraction *float64 `json:"remainingFraction"`
	ResetTime         string   `json:"resetTime"`
}

func fetchAntigravity(ctx context.Context, client *http.Client, pc config.ProviderConfig, warnBelowPct float64, proxy string) model.QuotaSnapshot {
	if pc.BridgeAccount != "" {
		return fetchAntigravityWeb(pc, warnBelowPct)
	}
	if pc.AGYUsageFile != "" {
		path := cred.ExpandPath(pc.AGYUsageFile)
		info, err := os.Stat(path)
		if err != nil || info.Size() > 2<<20 {
			return model.QuotaSnapshot{Status: model.StatusUnavailable, Message: "无法读取此账号的 agy 用量文件，请检查文件路径。"}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return model.QuotaSnapshot{Status: model.StatusUnavailable, Message: "无法读取此账号的 agy 用量文件。"}
		}
		snap := parseAGYUsage(data, warnBelowPct)
		snap.Endpoint = "file:agy /usage"
		if time.Since(info.ModTime()) > 10*time.Minute {
			snap.Status = model.StatusUnavailable
			snap.Message = "agy 用量文件超过 10 分钟未更新，请更新该账号的用量文件。"
		}
		return snap
	}
	if pc.IsAccount && (pc.Endpoint == "" || pc.Endpoint == defaultAntigravityDailyURL) {
		return model.QuotaSnapshot{Status: model.StatusUnavailable, Message: "agy 只提供当前登录账号；请为此账号指定独立更新的 agy 用量文件。"}
	}
	primaryURL := strings.TrimSpace(pc.Endpoint)
	if primaryURL == "" {
		primaryURL = defaultAntigravityDailyURL
	}
	if primaryURL == defaultAntigravityDailyURL {
		return fetchAGYUsage(ctx, warnBelowPct, proxy)
	}
	fallbackURL := strings.TrimSpace(pc.FallbackEndpoint)
	if fallbackURL == "" {
		fallbackURL = defaultAntigravityProdURL
	}

	token, err := resolveAntigravityToken(pc.Auth, !pc.IsAccount)
	if err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusUnavailable,
			Endpoint: primaryURL,
			Message:  fmt.Sprintf("未找到 Antigravity OAuth 凭证（可在配置中指定 cred_file 或设置 ANTIGRAVITY_OAUTH_TOKEN）: %v", err),
		}
	}

	endpoints := []string{primaryURL}
	if fallbackURL != "" && fallbackURL != primaryURL {
		endpoints = append(endpoints, fallbackURL)
	}

	reqPayload := map[string]any{}
	if proj := resolveGeminiProjectID(pc.ProjectID); proj != "" {
		reqPayload["project"] = proj
	}
	reqBytes, _ := json.Marshal(reqPayload)

	var lastErr string
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, bytes.NewReader(reqBytes))
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "antigravity/1.107.0")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return model.QuotaSnapshot{
				Status:   model.StatusUnavailable,
				Endpoint: ep,
				Message:  fmt.Sprintf("HTTP %d：Antigravity OAuth Token 已过期或无权限，请重新登录 Antigravity IDE / CLI", resp.StatusCode),
			}
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
			continue
		}

		snap := parseAntigravityResponse(body, ep, warnBelowPct)
		if len(snap.Windows) > 0 {
			return snap
		}
		lastErr = snap.Message
	}

	return model.QuotaSnapshot{
		Status:   model.StatusError,
		Endpoint: primaryURL,
		Message:  fmt.Sprintf("Antigravity 配额查询失败: %s", lastErr),
	}
}

// AGY's read-only /usage command lets the official client manage its own login.
func fetchAGYUsage(ctx context.Context, warnBelowPct float64, proxy string) model.QuotaSnapshot {
	out, err := CaptureAGYUsage(ctx, proxy)
	if err != nil {
		return model.QuotaSnapshot{Status: model.StatusUnavailable, Account: cred.AntigravityAccount(), Endpoint: "cli:agy /usage", Message: err.Error()}
	}
	return parseAGYUsage(out, warnBelowPct)
}

var agyVersionPattern = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

func supportsAGYUsage(version string) bool {
	parts := agyVersionPattern.FindStringSubmatch(version)
	if len(parts) != 4 {
		return false
	}
	major, _ := strconv.Atoi(parts[1])
	minor, _ := strconv.Atoi(parts[2])
	patch, _ := strconv.Atoi(parts[3])
	return major > 1 || (major == 1 && (minor > 1 || (minor == 1 && patch >= 11)))
}

// CaptureAGYUsage uses the official read-only command and keeps only quota data.
func CaptureAGYUsage(ctx context.Context, proxy string) ([]byte, error) {
	bin, err := findAGY()
	if err != nil {
		return nil, fmt.Errorf("未找到 Antigravity CLI（agy）。请安装并登录 agy 后重试。")
	}
	versionCmd := exec.CommandContext(ctx, bin, "--version")
	hideCommandWindow(versionCmd)
	version, err := versionCmd.Output()
	if err != nil || !supportsAGYUsage(string(version)) {
		return nil, fmt.Errorf("请将 Antigravity CLI 更新至 1.1.11 或更高版本后再读取用量。")
	}
	cmd := exec.CommandContext(ctx, bin, "-p", "/usage", "--output-format", "json")
	hideCommandWindow(cmd)
	cmd.Env = withProxyEnvironment(os.Environ(), proxy)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("无法读取 agy 用量，请检查 agy 登录状态、网络及代理设置。")
	}
	var result agyUsageResponse
	if err := json.Unmarshal(out, &result); err != nil || result.Command.Name != "usage" {
		return nil, fmt.Errorf("agy 未返回可识别的用量数据，请检查版本和登录状态。")
	}
	if snap := parseAGYUsage(out, 20); len(snap.Windows) == 0 {
		return nil, fmt.Errorf("agy 未返回可用的订阅额度。")
	}
	result.Account = cred.AntigravityAccount()
	return json.Marshal(result)
}

func findAGY() (string, error) {
	if path, err := exec.LookPath("agy"); err == nil {
		return path, nil
	}
	name := "agy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".gemini", "bin", name))
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		paths = append(paths, filepath.Join(local, "agy", "bin", name))
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("agy executable not found")
}

type agyUsageResponse struct {
	Account string `json:"account_email,omitempty"`
	Status  string `json:"status"`
	Command struct {
		Name string `json:"name"`
		Data struct {
			Groups []struct {
				Name    string `json:"name"`
				Buckets []struct {
					ID                string   `json:"id"`
					Name              string   `json:"name"`
					Window            string   `json:"window"`
					RemainingFraction *float64 `json:"remaining_fraction"`
					ResetTime         string   `json:"reset_time"`
					Disabled          bool     `json:"disabled"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

func parseAGYUsage(data []byte, warnBelowPct float64) model.QuotaSnapshot {
	var result agyUsageResponse
	if err := json.Unmarshal(data, &result); err != nil || result.Command.Name != "usage" {
		return model.QuotaSnapshot{Status: model.StatusUnavailable, Endpoint: "cli:agy /usage", Message: "agy 未返回可识别的用量数据，请检查版本和登录状态。"}
	}
	var windows []model.QuotaWindow
	for _, group := range result.Command.Data.Groups {
		for _, bucket := range group.Buckets {
			if bucket.Disabled || bucket.RemainingFraction == nil {
				continue
			}
			label := bucket.Name
			seconds := int64(0)
			switch bucket.Window {
			case "weekly":
				label, seconds = "每周额度", 604800
			case "5h":
				label, seconds = "5 小时额度", 18000
			}
			if group.Name != "" {
				label = group.Name + " · " + label
			}
			remaining := model.ClampPct(*bucket.RemainingFraction * 100)
			windows = append(windows, model.QuotaWindow{
				ID: bucket.ID, Label: label, Model: group.Name,
				RemainingPct: remaining, UsedPct: model.ClampPct(100 - remaining),
				WindowSeconds: seconds, ResetsAt: parseTimeFlexible(bucket.ResetTime),
			})
		}
	}
	if len(windows) == 0 {
		return model.QuotaSnapshot{Status: model.StatusUnavailable, Endpoint: "cli:agy /usage", Message: "agy 未返回可用的订阅额度，请检查登录方式及订阅状态。"}
	}
	return model.QuotaSnapshot{
		Account: cred.EmailForDisplay(result.Account),
		Plan:    "Antigravity CLI", Endpoint: "cli:agy /usage",
		Status: model.DeriveStatus(windows, warnBelowPct), Windows: windows, RawResponse: result.Command.Data,
	}
}

func resolveAntigravityToken(auth config.AuthConfig, allowFallback bool) (string, error) {
	candidatePaths := auth.CredJSONPaths
	if len(candidatePaths) == 0 {
		candidatePaths = []string{
			"access_token",
			"accessToken",
			"token",
			"accounts[0].access_token",
			"accounts[0].accessToken",
			"accounts[0].token",
		}
	}

	// 1. Explicit config token / env / cred_file
	if tok, err := auth.ResolveToken(auth.CredFile, candidatePaths...); err == nil && tok != "" {
		return tok, nil
	}
	if !allowFallback {
		return "", fmt.Errorf("请为此账号指定独立凭证")
	}

	// 2. Common local credential paths used by Antigravity / OpenCode / Gemini CLI
	fallbacks := []string{
		"~/.config/opencode/antigravity-accounts.json",
		"~/.antigravity/oauth_creds.json",
		"~/.gemini/oauth_creds.json",
	}
	for _, fp := range fallbacks {
		if fp == auth.CredFile {
			continue
		}
		if tok, err := cred.ExtractToken(fp, candidatePaths...); err == nil && tok != "" {
			return tok, nil
		}
	}
	return "", fmt.Errorf("checked config, env, and default Antigravity/Gemini credential paths")
}

func parseAntigravityResponse(body []byte, endpoint string, warnBelowPct float64) model.QuotaSnapshot {
	var parsed antigravityModelsResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpoint,
			Message:  fmt.Sprintf("解析 Antigravity 响应失败: %v", err),
		}
	}
	var rawObj any
	_ = json.Unmarshal(body, &rawObj)

	var windows []model.QuotaWindow
	if len(parsed.Models) > 0 {
		for modelKey, entry := range parsed.Models {
			if entry.QuotaInfo == nil || entry.QuotaInfo.RemainingFraction == nil {
				continue
			}
			remPct := model.ClampPct((*entry.QuotaInfo.RemainingFraction) * 100)
			usedPct := model.ClampPct(100 - remPct)
			label := strings.TrimSpace(entry.DisplayName)
			if label == "" {
				label = modelKey
			}
			windows = append(windows, model.QuotaWindow{
				ID:           modelKey,
				Label:        label,
				Model:        modelKey,
				RemainingPct: remPct,
				UsedPct:      usedPct,
				ResetsAt:     parseTimeFlexible(entry.QuotaInfo.ResetTime),
			})
		}
	} else if len(parsed.Buckets) > 0 {
		return parseGeminiBuckets(body, endpoint, "Google Antigravity", warnBelowPct)
	}

	sort.Slice(windows, func(i, j int) bool {
		return windows[i].Label < windows[j].Label
	})

	snap := model.QuotaSnapshot{
		Plan:        "Google Antigravity",
		Endpoint:    endpoint,
		Windows:     windows,
		RawResponse: rawObj,
	}
	if len(windows) == 0 {
		snap.Status = model.StatusUnavailable
		snap.Message = "接口返回成功，但未发现包含 quotaInfo 的模型条目"
	} else {
		snap.Status = model.DeriveStatus(windows, warnBelowPct)
	}
	return snap
}
