package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"ai-quota-monitor/internal/i18n"
	"ai-quota-monitor/internal/model"
)

const (
	colorReset  = "\033[0m"
	colorBold   = "\033[1m"
	colorDim    = "\033[2m"
	colorGreen  = "\033[32m"
	colorYellow = "\033[33m"
	colorRed    = "\033[31m"
	colorCyan   = "\033[36m"
)

// RenderTable prints a clean ANSI-styled terminal summary of all provider quotas.
func RenderTable(w io.Writer, snaps []model.QuotaSnapshot, demo bool, language string) {
	title := i18n.Text(language, "AI Coding Plan 额度监控")
	if demo {
		title += " [DEMO]"
	}
	fmt.Fprintf(w, "\n%s%s%s  %s(%s)%s\n", colorBold, title, colorReset, colorDim, time.Now().Format("2006-01-02 15:04:05"), colorReset)
	fmt.Fprintln(w, strings.Repeat("─", 76))

	for _, s := range snaps {
		badge := statusBadge(s.Status)
		plan := ""
		if s.Plan != "" {
			plan = fmt.Sprintf(" %s[%s]%s", colorCyan, s.Plan, colorReset)
		}
		fmt.Fprintf(w, "%s %s%s%s%s  %s%dms%s\n", badge, colorBold, s.Name, colorReset, plan, colorDim, s.LatencyMs, colorReset)

		if len(s.Windows) == 0 {
			if s.Message != "" {
				fmt.Fprintf(w, "   %s%s%s\n", colorDim, s.Message, colorReset)
			}
		} else {
			for _, win := range s.Windows {
				bar := progressBar(win.RemainingPct, 22)
				resetStr := formatReset(win.ResetsAt, language)
				absStr := ""
				if win.Used != nil && win.Limit != nil {
					absStr = fmt.Sprintf(" (%.0f/%.0f %s)", *win.Used, *win.Limit, win.Unit)
				}
				fmt.Fprintf(w, "   %-24s %s %5.1f%% %s%s  %s%s%s\n",
					truncate(win.Label, 24), bar, win.RemainingPct, i18n.Text(language, "剩余"), absStr, colorDim, resetStr, colorReset)
			}
		}

		for _, ex := range s.Extras {
			fmt.Fprintf(w, "   %s• %s: %s%s\n", colorDim, ex.Label, ex.Value, colorReset)
		}
		fmt.Fprintln(w)
	}
}

func statusBadge(st model.Status) string {
	switch st {
	case model.StatusOK:
		return colorGreen + "● OK   " + colorReset
	case model.StatusWarning:
		return colorYellow + "▲ LOW  " + colorReset
	case model.StatusExhausted:
		return colorRed + "✖ EMPTY" + colorReset
	case model.StatusUnavailable:
		return colorDim + "○ N/A  " + colorReset
	default:
		return colorRed + "! ERR  " + colorReset
	}
}

func progressBar(remPct float64, width int) string {
	filled := int((remPct / 100.0) * float64(width))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	color := colorGreen
	if remPct <= 0.1 {
		color = colorRed
	} else if remPct <= 20 {
		color = colorYellow
	}
	return fmt.Sprintf("%s[%s%s]%s", color, strings.Repeat("█", filled), strings.Repeat("░", width-filled), colorReset)
}

func formatReset(t *time.Time, language string) string {
	if t == nil {
		return ""
	}
	d := time.Until(*t)
	if d <= 0 {
		return i18n.Text(language, "即将重置")
	}
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return i18n.Format(language, "重置: %d天%d小时后", days, hours)
	}
	if hours > 0 {
		return i18n.Format(language, "重置: %d小时%d分后", hours, mins)
	}
	return i18n.Format(language, "重置: %d分钟后", mins)
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
