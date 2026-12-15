//go:build windows

package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"agy-unlocker/internal/vault"
)

var (
	modShell32       = syscall.NewLazyDLL("shell32.dll")
	procShellExecute = modShell32.NewProc("ShellExecuteW")
)

func DetectClientExe(savedPath string) string {
	dirName := vault.S(vault.KClientDirName)
	exeName := vault.S(vault.KClientExeName)

	candidates := []string{}
	if strings.TrimSpace(savedPath) != "" {
		candidates = append(candidates, strings.TrimSpace(savedPath))
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		candidates = append(candidates, filepath.Join(localApp, "Programs", dirName, exeName))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		candidates = append(candidates, filepath.Join(pf, dirName, exeName))
	}
	if pfx86 := os.Getenv("ProgramFiles(x86)"); pfx86 != "" {
		candidates = append(candidates, filepath.Join(pfx86, dirName, exeName))
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func IsClientRunning() bool {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return false
	}
	lockFp := filepath.Join(appData, vault.S(vault.KClientDirName), vault.S(vault.KClientLockName))
	if _, statErr := os.Stat(lockFp); statErr != nil {
		return false
	}
	f, err := os.Open(lockFp)
	if err == nil {
		_ = f.Close()
		return false
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		if errno, ok := pathErr.Err.(syscall.Errno); ok && errno == 32 {
			return true
		}
	}
	return false
}

func resolveLaunchPath(exePath string) string {
	return exePath
}

func ShellOpen(target string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	const swShowNormal = 1
	ret, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShowNormal)
	if ret <= 32 {
		return fmt.Errorf("打开失败")
	}
	return nil
}
