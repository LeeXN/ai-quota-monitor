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
	"ai-quota-monitor/internal/i18n"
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
		configPath = flag.String("config", "", "配置文件路径 / Configuration file path")
		listenAddr = flag.String("listen", "", "监听地址 / Listen address")
		cliMode    = flag.Bool("cli", false, "输出一次额度后退出 / Print a quota snapshot")
		jsonMode   = flag.Bool("json", false, "输出 JSON 后退出 / Print a JSON snapshot")
		demoMode   = flag.Bool("demo", false, "使用演示数据 / Use demo data")
		noBrowser  = flag.Bool("no-browser", false, "仅启动本地服务 / Start the local server only")
		initConfig = flag.Bool("init-config", false, "创建默认配置 / Create the default configuration")
		showVer    = flag.Bool("version", false, "显示版本号 / Show version")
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
			fmt.Fprintf(os.Stderr, "创建配置文件失败 / Could not create configuration: %v\n", err)
			os.Exit(1)
		}
		if created {
			fmt.Printf("已生成默认配置文件 / Created default configuration: %s\n", cfgPath)
		} else {
			fmt.Printf("配置文件已存在 / Configuration already exists: %s\n", cfgPath)
		}
		return
	}

	if _, err := config.EnsureConfigFile(cfgPath); err != nil {
		fmt.Fprintf(os.Stderr, "警告 / Warning: 自动初始化配置文件失败 / Could not initialize configuration (%v)\n", err)
	}

	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		if *demoMode {
			cfg = &config.Config{}
			config.ApplyDefaults(cfg)
		} else {
			fmt.Fprintf(os.Stderr, "加载配置失败 / Could not load configuration (%s): %v\n", cfgPath, err)
			os.Exit(1)
		}
	}

	settings, err := config.LoadSettings(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Text(cfg.Language, "加载个人设置失败"), err)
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
		cli.RenderTable(os.Stdout, snaps, *demoMode, cfg.Language)
		return
	}
	if !*demoMode && !*noBrowser {
		if executable, err := os.Executable(); err == nil {
			if _, err := bridge.UpgradeIfInstalled(executable); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Text(cfg.Language, "更新 Gemini 连接器失败"), err)
			}
		}
	}

	// Desktop app mode: bind localhost listener + open standalone app window
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Fallback to random port if default port is occupied
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Text(cfg.Language, "无法监听本地端口"), err)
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

	fmt.Printf("%s: %s\n", i18n.Text(cfg.Language, "AI Coding Plan 额度监控已启动"), appURL)
	fmt.Printf("%s: %s\n", i18n.Text(cfg.Language, "配置文件"), cfgPath)
	fmt.Println(i18n.Text(cfg.Language, "按 Ctrl+C 退出。"))

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Text(cfg.Language, "HTTP 服务异常退出"), err)
			os.Exit(1)
		}
	}()

	// A native desktop widget (Windows / Linux GTK3) keeps refreshing without a browser.
	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if !*noBrowser && desktop.SupportsWidget() {
		if err := desktop.RunWidget(stopCtx, appURL, cfgPath, engine, !cfg.ShouldOpenBrowser()); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", i18n.Text(cfg.Language, "启动桌面挂件失败"), err)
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
