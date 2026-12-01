package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/cred"
	"ai-quota-monitor/internal/model"
)

type normalizedCmdOutput struct {
	Plan    string              `json:"plan"`
	Status  model.Status        `json:"status"`
	Message string              `json:"message"`
	Windows []model.QuotaWindow `json:"windows"`
	Extras  []model.ExtraMetric `json:"extras"`
}

func fetchCommand(ctx context.Context, pc config.ProviderConfig, warnBelowPct float64, proxy string) model.QuotaSnapshot {
	if pc.Command == nil || strings.TrimSpace(pc.Command.Bin) == "" {
		return model.QuotaSnapshot{
			Status:  model.StatusError,
			Message: "command provider 缺少 command.bin 配置",
		}
	}

	bin := cred.ExpandPath(pc.Command.Bin)
	args := make([]string, len(pc.Command.Args))
	for i, a := range pc.Command.Args {
		if strings.HasPrefix(a, "~/") || strings.HasPrefix(a, `~\`) {
			args[i] = cred.ExpandPath(a)
		} else {
			args[i] = cred.ExpandEnvString(a)
		}
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	env := withProxyEnvironment(os.Environ(), proxy)
	for k, v := range pc.Command.Env {
		env = append(env, k+"="+cred.ExpandEnvString(v))
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	endpointLabel := fmt.Sprintf("cmd:%s %s", pc.Command.Bin, strings.Join(pc.Command.Args, " "))
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpointLabel,
			Message:  fmt.Sprintf("执行命令失败: %s", errMsg),
		}
	}

	outBytes := bytes.TrimSpace(stdout.Bytes())
	if len(outBytes) == 0 {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpointLabel,
			Message:  "命令执行完成，但标准输出为空",
		}
	}

	if strings.EqualFold(pc.Command.ParseMode, "mapping") && pc.Command.Mapping != nil {
		var doc any
		if err := json.Unmarshal(outBytes, &doc); err != nil {
			return model.QuotaSnapshot{
				Status:   model.StatusError,
				Endpoint: endpointLabel,
				Message:  fmt.Sprintf("命令输出不是合法 JSON: %v", err),
			}
		}
		return applyHTTPMappings(doc, pc.Command.Mapping, endpointLabel, warnBelowPct)
	}

	var parsed normalizedCmdOutput
	if err := json.Unmarshal(outBytes, &parsed); err != nil {
		return model.QuotaSnapshot{
			Status:   model.StatusError,
			Endpoint: endpointLabel,
			Message:  fmt.Sprintf("解析命令标准 JSON 输出失败: %v", err),
		}
	}
	var rawObj any
	_ = json.Unmarshal(outBytes, &rawObj)

	for i := range parsed.Windows {
		w := &parsed.Windows[i]
		if w.RemainingPct == 0 && w.UsedPct > 0 {
			w.RemainingPct = model.ClampPct(100 - w.UsedPct)
		} else if w.UsedPct == 0 && w.RemainingPct > 0 {
			w.UsedPct = model.ClampPct(100 - w.RemainingPct)
		}
	}

	status := parsed.Status
	if status == "" {
		status = model.DeriveStatus(parsed.Windows, warnBelowPct)
	}

	return model.QuotaSnapshot{
		Plan:        parsed.Plan,
		Status:      status,
		Message:     parsed.Message,
		Windows:     parsed.Windows,
		Extras:      parsed.Extras,
		Endpoint:    endpointLabel,
		RawResponse: rawObj,
	}
}
