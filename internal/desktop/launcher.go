package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// OpenAppWindow launches the dashboard in a chromeless desktop app window (Edge/Chrome/Chromium --app=...)
// and gracefully falls back to the OS default browser if none are found.
func OpenAppWindow(targetURL string) error {
	switch runtime.GOOS {
	case "windows":
		if tryWindowsAppMode(targetURL) {
			return nil
		}
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL).Start()

	case "linux":
		if tryLinuxAppMode(targetURL) {
			return nil
		}
		if _, err := exec.LookPath("xdg-open"); err == nil {
			return exec.Command("xdg-open", targetURL).Start()
		}
		return fmt.Errorf("未找到可用浏览器或 xdg-open，请手动打开 %s", targetURL)

	case "darwin":
		return exec.Command("open", targetURL).Start()

	default:
		return fmt.Errorf("unsupported OS %s, please open %s manually", runtime.GOOS, targetURL)
	}
}

func tryWindowsAppMode(targetURL string) bool {
	candidates := []string{
		"msedge.exe",
		"chrome.exe",
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
	}
	for _, bin := range candidates {
		if bin == "" {
			continue
		}
		resolved, err := exec.LookPath(bin)
		if err != nil {
			if _, statErr := os.Stat(bin); statErr != nil {
				continue
			}
			resolved = bin
		}
		cmd := exec.Command(resolved,
			"--app="+targetURL,
			"--window-size=1100,760",
		)
		if err := cmd.Start(); err == nil {
			return true
		}
	}
	return false
}

func tryLinuxAppMode(targetURL string) bool {
	browsers := []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"microsoft-edge",
		"microsoft-edge-stable",
		"brave-browser",
	}
	for _, b := range browsers {
		resolved, err := exec.LookPath(b)
		if err != nil {
			continue
		}
		cmd := exec.Command(resolved,
			"--app="+targetURL,
			"--window-size=1100,760",
		)
		if err := cmd.Start(); err == nil {
			return true
		}
	}
	return false
}
