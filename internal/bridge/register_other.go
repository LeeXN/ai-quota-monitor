//go:build !windows

package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func registerHost(manifestPath string) error {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("读取浏览器连接器清单失败: %w", err)
	}
	dirs, err := nativeHostDirs()
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("创建浏览器连接器目录 %s 失败: %w", dir, err)
		}
		target := filepath.Join(dir, HostName+".json")
		if err := replaceFile(target, data); err != nil {
			return fmt.Errorf("写入浏览器连接器清单 %s 失败: %w", target, err)
		}
	}
	return nil
}

func nativeHostDirs() ([]string, error) {
	configBase, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("无法定位用户配置目录: %w", err)
	}
	home, _ := os.UserHomeDir()
	var required, optional []string
	switch runtime.GOOS {
	case "linux":
		required = []string{
			filepath.Join(configBase, "google-chrome"),
			filepath.Join(configBase, "chromium"),
			filepath.Join(configBase, "microsoft-edge"),
		}
		optional = []string{
			filepath.Join(configBase, "google-chrome-beta"),
			filepath.Join(configBase, "google-chrome-unstable"),
			filepath.Join(configBase, "BraveSoftware", "Brave-Browser"),
			filepath.Join(configBase, "vivaldi"),
			filepath.Join(configBase, "opera"),
		}
		if home != "" {
			optional = append(optional, filepath.Join(home, "snap", "chromium", "common", "chromium"))
		}
	case "darwin":
		required = []string{
			filepath.Join(configBase, "Google", "Chrome"),
			filepath.Join(configBase, "Chromium"),
			filepath.Join(configBase, "Microsoft Edge"),
		}
		optional = []string{
			filepath.Join(configBase, "BraveSoftware", "Brave-Browser"),
			filepath.Join(configBase, "Vivaldi"),
		}
	default:
		return nil, fmt.Errorf("当前系统 %s 暂不支持自动注册 Gemini 浏览器连接器", runtime.GOOS)
	}

	dirs := make([]string, 0, len(required)+len(optional))
	for _, base := range required {
		dirs = append(dirs, filepath.Join(base, "NativeMessagingHosts"))
	}
	for _, base := range optional {
		if info, err := os.Stat(base); err == nil && info.IsDir() {
			dirs = append(dirs, filepath.Join(base, "NativeMessagingHosts"))
		}
	}
	return dirs, nil
}
