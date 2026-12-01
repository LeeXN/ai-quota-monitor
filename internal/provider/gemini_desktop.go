package provider

import (
	"fmt"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
)

func fetchGeminiDesktop(pc config.ProviderConfig, warnBelowPct float64) model.QuotaSnapshot {
	missing := model.QuotaSnapshot{Status: model.StatusUnavailable, LinkURL: "https://gemini.google.com/usage",
		Message: "请在设置中安装 Gemini 连接器，并在浏览器中登录 Gemini。"}
	if pc.BridgeAccount != "" {
		accounts, _ := bridge.Accounts()
		for _, account := range accounts {
			if account.ID == pc.BridgeAccount {
				missing.Account = account.Email
				break
			}
		}
	}
	if pc.IsAccount && pc.BridgeAccount == "" {
		missing.Message = "请在采集源设置中为此账号选择独立的 Gemini 浏览器账号。"
		return missing
	}
	readings, err := bridge.Readings()
	if err != nil || len(readings) == 0 {
		return missing
	}
	if pc.BridgeAccount == "" && len(readings) > 1 {
		missing.Message = "检测到多个 Gemini 浏览器账号，请在采集源设置中选择要监控的账号。"
		return missing
	}
	var reading *bridge.Reading
	for i := range readings {
		if pc.BridgeAccount == "" || readings[i].ID() == pc.BridgeAccount {
			reading = &readings[i]
			break
		}
	}
	if reading == nil {
		missing.Message = "尚未收到该 Gemini 账号的数据，请在对应浏览器配置中打开 Gemini。"
		return missing
	}
	var windows []model.QuotaWindow
	for _, item := range reading.Windows {
		id, label, seconds := "five-hour", "5 小时额度", int64(5*60*60)
		if item.Kind == 2 {
			id, label, seconds = "weekly", "每周额度", 7*24*60*60
		}
		// Gemini's browser RPC reports the fraction used, unlike agy's
		// remaining_fraction. Normalize both to remaining percentage.
		used := model.ClampPct(item.Ratio * 100)
		remaining := 100 - used
		windows = append(windows, model.QuotaWindow{ID: id, Label: label, Model: "Gemini", RemainingPct: remaining,
			UsedPct: used, WindowSeconds: seconds, ResetsAt: parseTimeFlexible(item.Reset)})
	}
	account := reading.AccountEmail
	if account == "" {
		account = missing.Account
	}
	snap := model.QuotaSnapshot{Status: model.DeriveStatus(windows, warnBelowPct), Windows: windows,
		Account: account, LinkURL: "https://gemini.google.com/usage", Endpoint: "browser:gemini", Plan: "Gemini 应用"}
	if time.Since(time.Unix(reading.ObservedAt, 0)) > 10*time.Minute {
		snap.Status = model.StatusUnavailable
		snap.Message = fmt.Sprintf("数据上次同步于 %s；请打开对应的 Gemini 浏览器页面以更新。", time.Unix(reading.ObservedAt, 0).Local().Format("01-02 15:04"))
	}
	return snap
}
