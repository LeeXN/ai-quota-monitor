//go:build windows

package cred

import (
	"encoding/json"
	"syscall"
	"unsafe"
)

type windowsCredential struct {
	Flags, Type             uint32
	TargetName, Comment     *uint16
	LastWritten             [2]uint32
	CredentialBlobSize      uint32
	CredentialBlob          *byte
	Persist, AttributeCount uint32
	Attributes              *byte
	TargetAlias, UserName   *uint16
}

// AntigravityAccount reads only the non-secret account email from the one
// Windows Credential Manager entry used by the installed agy CLI.
func AntigravityAccount() string {
	advapi := syscall.NewLazyDLL("advapi32.dll")
	read := advapi.NewProc("CredReadW")
	free := advapi.NewProc("CredFree")
	target, _ := syscall.UTF16PtrFromString("gemini:antigravity")
	var credential *windowsCredential
	result, _, _ := read.Call(uintptr(unsafe.Pointer(target)), 1, 0, uintptr(unsafe.Pointer(&credential)))
	if result == 0 || credential == nil {
		return ""
	}
	defer free.Call(uintptr(unsafe.Pointer(credential)))
	if credential.CredentialBlob == nil || credential.CredentialBlobSize == 0 || credential.CredentialBlobSize > 1<<20 {
		return ""
	}
	data := unsafe.Slice(credential.CredentialBlob, int(credential.CredentialBlobSize))
	var metadata struct {
		Email string `json:"id_token_email"`
	}
	if json.Unmarshal(data, &metadata) != nil {
		return ""
	}
	return EmailForDisplay(metadata.Email)
}
