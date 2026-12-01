package provider

import (
	"fmt"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/model"
)

func fetchAntigravityWeb(pc config.ProviderConfig, warnBelowPct float64) model.QuotaSnapshot {
	missing := model.QuotaSnapshot{Status: model.StatusUnavailable, Endpoint: "browser:antigravity", LinkURL: "https://antigravity.google.com/", Message: "请在对应浏览器账号的 Antigravity 页面打开 Models & Usage。"}
	readings, err := bridge.AntigravityReadings()
	if err != nil {
		return missing
	}
	for _, reading := range readings {
		if reading.ID() != pc.BridgeAccount {
			continue
		}
		snap := model.QuotaSnapshot{Account: reading.AccountEmail, Plan: reading.Plan, Endpoint: "browser:antigravity", LinkURL: missing.LinkURL}
		for _, item := range reading.Windows {
			period, seconds := "每周额度", int64(7*24*60*60)
			if item.Period == "five_hour" {
				period, seconds = "5 小时额度", 5*60*60
			}
			label := item.Group + " · " + period
			if item.NotApplicable {
				snap.Extras = append(snap.Extras, model.ExtraMetric{Label: label, Value: "暂不适用"})
				continue
			}
			if item.Remaining == nil {
				continue
			}
			remaining := model.ClampPct(*item.Remaining)
			snap.Windows = append(snap.Windows, model.QuotaWindow{ID: item.Group + "|" + item.Period, Label: label, Model: item.Group, RemainingPct: remaining, UsedPct: 100 - remaining, WindowSeconds: seconds, ResetsAt: parseTimeFlexible(item.Reset)})
		}
		if len(snap.Windows) == 0 {
			return missing
		}
		snap.Status = model.DeriveStatus(snap.Windows, warnBelowPct)
		if time.Since(time.Unix(reading.ObservedAt, 0)) > 10*time.Minute {
			snap.Status = model.StatusUnavailable
			snap.Message = fmt.Sprintf("数据上次同步于 %s；请重新打开该账号的 Models & Usage。", time.Unix(reading.ObservedAt, 0).Local().Format("01-02 15:04"))
		}
		return snap
	}
	return missing
}
