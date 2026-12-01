//go:build !windows

package cred

// Non-Windows keyrings differ by desktop environment; allow a manual label.
func AntigravityAccount() string { return "" }
