//go:build !windows && !linux

package desktop

import (
	"ai-quota-monitor/internal/provider"
	"context"
)

func SupportsWidget() bool { return false }

func RunWidget(context.Context, string, string, *provider.Engine, bool) error { return nil }
