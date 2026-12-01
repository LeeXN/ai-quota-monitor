//go:build !windows

package bridge

import "errors"

func registerHost(string) error {
	return errors.New("Gemini 浏览器连接器目前只支持 Windows")
}
