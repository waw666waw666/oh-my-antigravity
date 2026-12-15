//go:build darwin

package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"agy-unlocker/internal/vault"
)

func resolveLaunchPath(exePath string) string {
	return resolveMacOSAppBinary(exePath)
}

func DetectClientExe(savedPath string) string {
	dirName := vault.S(vault.KClientDirName)
	binName := vault.S(vault.KClientLinuxBin)

	candidates := []string{}
	if s := strings.TrimSpace(savedPath); s != "" {
		candidates = append(candidates, s)
	}
	candidates = append(candidates,
		filepath.Join("/Applications", dirName+".app"),
		filepath.Join("/Applications", dirName+".app", "Contents", "MacOS", dirName),
		filepath.Join("/Applications", dirName+".app", "Contents", "MacOS", binName),
	)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "Applications", dirName+".app"),
			filepath.Join(home, "Applications", dirName+".app", "Contents", "MacOS", dirName),
			filepath.Join(home, "Applications", dirName+".app", "Contents", "MacOS", binName),
		)
	}
	for _, name := range []string{binName, dirName} {
		if found, err := exec.LookPath(name); err == nil && found != "" {
			candidates = append(candidates, found)
		}
	}
	candidates = append(candidates,
		filepath.Join("/opt/homebrew/bin", binName),
		filepath.Join("/usr/local/bin", binName),
	)

	seen := make(map[string]bool, len(candidates))
	for _, raw := range candidates {
		resolved := resolveMacOSAppBinary(raw)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		if info, err := os.Stat(resolved); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return resolved
		}
	}
	return ""
}

func IsClientRunning() bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	appSupport := filepath.Join(home, "Library", "Application Support")
	lockName := vault.S(vault.KClientLinuxLock)
	dirName := vault.S(vault.KClientDirName)
	binName := vault.S(vault.KClientLinuxBin)

	for _, dir := range []string{dirName, binName} {
		lockPath := filepath.Join(appSupport, dir, lockName)
		target, err := os.Readlink(lockPath)
		if err != nil {
			continue
		}
		if pid := parseSingletonLockPID(target); pid > 0 {
			err := syscall.Kill(pid, 0)
			if err == nil || errors.Is(err, syscall.EPERM) {
				return true
			}
		}
	}
	return false
}

func ShellOpen(target string) error {
	return exec.Command("open", target).Start()
}
