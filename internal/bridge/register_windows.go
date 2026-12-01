//go:build windows

package bridge

import (
	"fmt"
	"os/exec"
	"syscall"
)

func registerHost(path string) error {
	for _, browser := range []string{"Google\\Chrome", "Microsoft\\Edge", "Chromium"} {
		key := `HKCU\Software\` + browser + `\NativeMessagingHosts\` + HostName
		cmd := exec.Command("reg.exe", "add", key, "/ve", "/t", "REG_SZ", "/d", path, "/f")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("注册 %s 浏览器连接器: %w", browser, err)
		}
	}
	return nil
}
