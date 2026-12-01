package cred

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"ai-quota-monitor/internal/jsonpath"
)

var windowsVariable = regexp.MustCompile(`%([^%]+)%`)

// ExpandPath accepts home-relative, native absolute, and environment-variable paths.
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = os.ExpandEnv(p)
	if runtime.GOOS == "windows" {
		p = windowsVariable.ReplaceAllStringFunc(p, func(part string) string {
			if value, ok := os.LookupEnv(part[1 : len(part)-1]); ok {
				return value
			}
			return part
		})
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return filepath.Clean(p)
}

// ExpandEnvString expands ${VAR} and $VAR placeholders in a string (such as header values or tokens).
func ExpandEnvString(s string) string {
	if s == "" {
		return ""
	}
	return os.ExpandEnv(s)
}

// ReadJSONFile reads and parses a JSON file into a generic map/any structure.
func ReadJSONFile(path string) (any, error) {
	resolved := ExpandPath(path)
	if resolved == "" {
		return nil, fmt.Errorf("empty credential file path")
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("invalid JSON in %s: %w", resolved, err)
	}
	return doc, nil
}

// ExtractToken tries multiple candidate JSON paths from a file and returns the first non-empty string.
func ExtractToken(path string, candidatePaths ...string) (string, error) {
	doc, err := ReadJSONFile(path)
	if err != nil {
		return "", err
	}
	for _, jp := range candidatePaths {
		if val, ok := jsonpath.GetString(doc, jp); ok && strings.TrimSpace(val) != "" {
			return strings.TrimSpace(val), nil
		}
	}
	return "", fmt.Errorf("no matching token field found in %s (checked: %s)", ExpandPath(path), strings.Join(candidatePaths, ", "))
}

// ResolveToken resolves a credential token in priority order:
// 1. Direct literal value (with env expansion)
// 2. Environment variable name
// 3. Local JSON file + JSON path(s)
func ResolveToken(literal, envVar, filePath string, fileJSONPaths ...string) (string, string, error) {
	if s := strings.TrimSpace(ExpandEnvString(literal)); s != "" {
		return s, "config", nil
	}
	if envVar != "" {
		if v := strings.TrimSpace(os.Getenv(envVar)); v != "" {
			return v, "env:" + envVar, nil
		}
	}
	if filePath != "" {
		paths := fileJSONPaths
		if len(paths) == 0 {
			paths = []string{"access_token", "token", "tokens.access_token", "claudeAiOauth.accessToken", "oauth_token"}
		}
		tok, err := ExtractToken(filePath, paths...)
		if err == nil && tok != "" {
			return tok, "file:" + ExpandPath(filePath), nil
		}
		return "", "", err
	}
	return "", "", fmt.Errorf("no credential configured")
}
