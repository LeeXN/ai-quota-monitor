package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"ai-quota-monitor/internal/bridge"
	"ai-quota-monitor/internal/cli"
	"ai-quota-monitor/internal/config"
	"ai-quota-monitor/internal/desktop"
	"ai-quota-monitor/internal/provider"
	"ai-quota-monitor/internal/server"
)

const version = "0.1.0"

func main() {
	// Chromium starts this same binary as its per-user native messaging host.
	if len(os.Args) > 1 && (os.Args[1] == "--native-bridge" || strings.EqualFold(os.Args[1], "chrome-extension://"+bridge.ExtensionID+"/")) {
		_ = bridge.ServeNative(os.Stdin, os.Stdout)
		return
	}
	var (
		configPath = flag.String("config", "", "配置文件路径（默认自动定位或创建 config.jsonc）")
		listenAddr = flag.String("listen", "", "覆盖本地监听地址，如 127.0.0.1:18420")
		cliMode    = flag.Bool("cli", false, "在终端输出一次彩色进度条后退出")
		jsonMode   = flag.Bool("json", false, "以纯 JSON 输出一次额度快照（适合 Waybar/Polybar/脚本集成）")
		demoMode   = flag.Bool("demo", false, "使用内置模拟数据预览界面，无需真实凭证")
		noBrowser  = flag.Bool("no-browser", false, "仅启动本地 HTTP 服务，不自动弹出桌面窗口")
		initConfig = flag.Bool("init-config", false, "生成默认 config.jsonc 模板后退出")
		showVer    = flag.Bool("version", false, "显示版本号")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("ai-quota-monitor v%s\n", version)
		return
	}

	cfgPath := *configPath
	if cfgPath == "" {
		cfgPath = config.DefaultConfigPath()
	}
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}

	if *initConfig {
		created, err := config.EnsureConfigFile(cfgPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "创建配置文件失败: %v\n", err)
			os.Exit(1)
		}
		if created {
			fmt.Printf("已生成默认配置文件: %s\n", cfgPath)
		} else {
			fmt.Printf("配置文件已存在: %s\n", cfgPath)
		}
		return
	}

	if _, err := config.EnsureConfigFile(cfgPath); err != nil {
		fmt.Fprintf(os.Stderr, "警告: 自动初始化配置文件失败 (%v)\n", err)
	}

	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		if *demoMode {
			cfg = &config.Config{}
			config.ApplyDefaults(cfg)
		} else {
			fmt.Fprintf(os.Stderr, "加载配置失败 (%s): %v\n", cfgPath, err)
			os.Exit(1)
		}
	}

	settings, err := config.LoadSettings(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载个人设置失败: %v\n", err)
		os.Exit(1)
	}
	cfg = settings.Apply(cfg)

	addr := cfg.ListenAddr
	if *listenAddr != "" {
		addr = *listenAddr
	}

	engine := provider.NewEngine(cfg, *demoMode)

	// One-shot CLI or JSON output mode
	if *cliMode || *jsonMode {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.TimeoutSec+10)*time.Second)
		defer cancel()
		snaps := engine.RefreshAll(ctx)
		if *jsonMode {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(snaps)
			return
		}
		cli.RenderTable(os.Stdout, snaps, *demoMode)
		return
	}
	if !*demoMode && !*noBrowser {
		if executable, err := os.Executable(); err == nil {
			if _, err := bridge.UpgradeIfInstalled(executable); err != nil {
				fmt.Fprintf(os.Stderr, "更新 Gemini 连接器失败: %v\n", err)
			}
		}
	}

	// Desktop app mode: bind localhost listener + open standalone app window
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Fallback to random port if default port is occupied
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "无法监听本地端口: %v\n", err)
			os.Exit(1)
		}
	}

	appURL := "http://" + ln.Addr().String()
	srv := server.New(cfg, cfgPath, *demoMode, engine)
	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	engine.StartRefresh()

	fmt.Printf("AI Coding Plan 额度监控已启动: %s\n", appURL)
	fmt.Printf("配置文件: %s\n", cfgPath)
	fmt.Println("按 Ctrl+C 退出。")

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "HTTP 服务异常退出: %v\n", err)
			os.Exit(1)
		}
	}()

	// A native desktop widget (Windows / Linux GTK3) keeps refreshing without a browser.
	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*noBrowser && desktop.SupportsWidget() {
		if err := desktop.RunWidget(stopCtx, appURL, cfgPath, engine, !cfg.ShouldOpenBrowser()); err != nil {
			fmt.Fprintf(os.Stderr, "启动桌面挂件失败: %v\n", err)
			if cfg.ShouldOpenBrowser() {
				_ = desktop.OpenAppWindow(appURL)
			}
			<-stopCtx.Done()
		}
	} else {
		if !*noBrowser && cfg.ShouldOpenBrowser() {
			_ = desktop.OpenAppWindow(appURL)
		}
		<-stopCtx.Done()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}
