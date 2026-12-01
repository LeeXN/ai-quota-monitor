package cred

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCredentialPathsExpandOnWindows(t *testing.T) {
	root := t.TempDir()
	t.Setenv("AQM_CREDENTIAL_DIR", root)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", root)
		if got, want := ExpandPath(`%AQM_CREDENTIAL_DIR%\.codex\auth.json`), filepath.Join(root, ".codex", "auth.json"); got != want {
			t.Fatalf("Windows environment path = %q, want %q", got, want)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ExpandPath("~/.codex/auth.json"), filepath.Join(home, ".codex", "auth.json"); got != want {
		t.Fatalf("home-relative path = %q, want %q", got, want)
	}
}
