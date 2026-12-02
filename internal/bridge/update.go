package bridge

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var versionNumber = regexp.MustCompile(`^[0-9]{1,5}(\.[0-9]{1,5}){0,3}$`)

// Publish a complete file before a running browser or native host can read it.
func replaceFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".connector-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func bundledVersion() string {
	data, _ := extension.ReadFile("extension/manifest.json")
	var manifest struct{ Version string }
	_ = json.Unmarshal(data, &manifest)
	return manifest.Version
}

type ConnectorStatus struct {
	Version string `json:"version"`
	Current int    `json:"current"`
	Older   int    `json:"older"`
}

// Count recent browser acknowledgements. Staged files alone do not prove that
// an extension is installed or running in any particular browser profile.
func Status() ConnectorStatus {
	status := ConnectorStatus{Version: bundledVersion()}
	dirs, err := dataDirs()
	if err != nil {
		return status
	}
	type clientEntry struct {
		version string
		modTime time.Time
	}
	seen := map[string]clientEntry{}
	for _, dir := range dirs {
		clients := filepath.Join(dir, "clients")
		files, _ := os.ReadDir(clients)
		for _, file := range files {
			info, err := file.Info()
			if err != nil || !info.Mode().IsRegular() || len(file.Name()) != 32 || info.Size() > 24 || time.Since(info.ModTime()) > 2*time.Minute {
				continue
			}
			data, err := os.ReadFile(filepath.Join(clients, file.Name()))
			if err != nil {
				continue
			}
			if prev, ok := seen[file.Name()]; !ok || info.ModTime().After(prev.modTime) {
				seen[file.Name()] = clientEntry{version: strings.TrimSpace(string(data)), modTime: info.ModTime()}
			}
		}
	}
	for _, entry := range seen {
		if entry.version == status.Version {
			status.Current++
		} else {
			status.Older++
		}
	}
	return status
}

func checkConnector(data []byte) ([]byte, error) {
	var client struct{ Profile, Version string }
	if json.Unmarshal(data, &client) != nil || len(client.Profile) != 32 || !versionNumber.MatchString(client.Version) {
		return nil, errors.New("invalid connector check")
	}
	if _, err := hex.DecodeString(client.Profile); err != nil {
		return nil, err
	}
	dir, err := dataDir()
	if err != nil {
		return nil, err
	}
	clients := filepath.Join(dir, "clients")
	if err := os.MkdirAll(clients, 0700); err != nil {
		return nil, err
	}
	if err := replaceFile(filepath.Join(clients, client.Profile), []byte(client.Version)); err != nil {
		return nil, err
	}
	// Installed last, after every script and the host registration are ready.
	// Confined browser sandboxes (e.g. Snap Chromium) write to a separate dataDir
	// that does not contain installed-version; fall back to the bundled version.
	version, err := os.ReadFile(filepath.Join(dir, "installed-version"))
	target := strings.TrimSpace(string(version))
	if err != nil {
		target = bundledVersion()
	}
	if !versionNumber.MatchString(target) {
		return nil, errors.New("invalid staged version")
	}
	return json.Marshal(map[string]string{"version": target})
}
