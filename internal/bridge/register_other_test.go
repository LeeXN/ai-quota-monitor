//go:build !windows

package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInstallRegistersNativeMessagingHostsOnUnix(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skipf("unsupported test OS: %s", runtime.GOOS)
	}
	tmpHome := t.TempDir()
	tmpConfig := filepath.Join(tmpHome, ".config")
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpConfig)
	t.Setenv("LOCALAPPDATA", "")

	// Pre-create one optional browser dir to verify optional detection.
	var braveBase, operaBase string
	if runtime.GOOS == "linux" {
		braveBase = filepath.Join(tmpConfig, "BraveSoftware", "Brave-Browser")
		operaBase = filepath.Join(tmpConfig, "opera")
	} else {
		appSupport := filepath.Join(tmpHome, "Library", "Application Support")
		braveBase = filepath.Join(appSupport, "BraveSoftware", "Brave-Browser")
		operaBase = filepath.Join(appSupport, "Vivaldi")
	}
	if err := os.MkdirAll(braveBase, 0755); err != nil {
		t.Fatal(err)
	}

	fakeExe := filepath.Join(tmpHome, "ai-quota-monitor")
	if err := os.WriteFile(fakeExe, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	extDir, err := Install(fakeExe)
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(extDir, "manifest.json")); err != nil {
		t.Fatalf("extension manifest missing: %v", err)
	}

	var expectedDirs []string
	if runtime.GOOS == "linux" {
		expectedDirs = []string{
			filepath.Join(tmpConfig, "google-chrome", "NativeMessagingHosts"),
			filepath.Join(tmpConfig, "chromium", "NativeMessagingHosts"),
			filepath.Join(tmpConfig, "microsoft-edge", "NativeMessagingHosts"),
			filepath.Join(braveBase, "NativeMessagingHosts"),
		}
	} else {
		appSupport := filepath.Join(tmpHome, "Library", "Application Support")
		expectedDirs = []string{
			filepath.Join(appSupport, "Google", "Chrome", "NativeMessagingHosts"),
			filepath.Join(appSupport, "Chromium", "NativeMessagingHosts"),
			filepath.Join(appSupport, "Microsoft Edge", "NativeMessagingHosts"),
			filepath.Join(braveBase, "NativeMessagingHosts"),
		}
	}

	for _, dir := range expectedDirs {
		hostFile := filepath.Join(dir, HostName+".json")
		raw, err := os.ReadFile(hostFile)
		if err != nil {
			t.Fatalf("missing host manifest %s: %v", hostFile, err)
		}
		var manifest struct {
			Name           string   `json:"name"`
			Path           string   `json:"path"`
			Type           string   `json:"type"`
			AllowedOrigins []string `json:"allowed_origins"`
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatalf("invalid manifest JSON in %s: %v", hostFile, err)
		}
		if manifest.Name != HostName || manifest.Path != fakeExe || manifest.Type != "stdio" {
			t.Fatalf("unexpected manifest in %s: %+v", hostFile, manifest)
		}
		if len(manifest.AllowedOrigins) != 1 || manifest.AllowedOrigins[0] != "chrome-extension://"+ExtensionID+"/" {
			t.Fatalf("unexpected allowed_origins in %s: %+v", hostFile, manifest.AllowedOrigins)
		}
	}

	// Non-existent optional browser should not be created.
	if _, err := os.Stat(filepath.Join(operaBase, "NativeMessagingHosts")); !os.IsNotExist(err) {
		t.Fatalf("unexpected optional browser host dir created: %s", operaBase)
	}

	// UpgradeIfInstalled should succeed when already installed.
	upgraded, err := UpgradeIfInstalled(fakeExe)
	if err != nil || !upgraded {
		t.Fatalf("UpgradeIfInstalled() = (%v, %v), want (true, nil)", upgraded, err)
	}
}
