//go:build !windows

package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"agy-unlocker/internal/vault"
)

func DetectClientExe(savedPath string) string {
	binName := vault.S(vault.KClientLinuxBin)
	dirName := vault.S(vault.KClientDirName)

	candidates := []string{}
	if s := strings.TrimSpace(savedPath); s != "" {
		candidates = append(candidates, s)
	}
	for _, name := range []string{binName, dirName, binName + "-desktop"} {
		if found, err := exec.LookPath(name); err == nil && found != "" {
			candidates = append(candidates, found)
		}
	}
	candidates = append(candidates,
		filepath.Join("/usr/bin", binName),
		filepath.Join("/usr/local/bin", binName),
		filepath.Join("/opt", dirName, binName),
		filepath.Join("/opt", binName, binName),
		filepath.Join("/usr/share", binName, binName),
		filepath.Join("/snap/bin", binName),
	)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", binName),
			filepath.Join(home, "Applications", dirName+".AppImage"),
		)
	}

	seen := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return c
		}
	}
	return ""
}

func IsClientRunning() bool {
	cfgBase := os.Getenv("XDG_CONFIG_HOME")
	if cfgBase == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return false
		}
		cfgBase = filepath.Join(home, ".config")
	}
	lockName := vault.S(vault.KClientLinuxLock)
	dirName := vault.S(vault.KClientDirName)
	binName := vault.S(vault.KClientLinuxBin)

	for _, dir := range []string{dirName, binName} {
		lockPath := filepath.Join(cfgBase, dir, lockName)
		target, err := os.Readlink(lockPath)
		if err != nil {
			continue
		}
		if pid := parseSingletonLockPID(target); pid > 0 {
			if _, statErr := os.Stat(filepath.Join("/proc", strconv.Itoa(pid))); statErr == nil {
				return true
			}
		}
	}
	return false
}

func parseSingletonLockPID(linkTarget string) int {
	idx := strings.LastIndexByte(linkTarget, '-')
	if idx < 0 || idx+1 >= len(linkTarget) {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(linkTarget[idx+1:]))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func ShellOpen(target string) error {
	return exec.Command("xdg-open", target).Start()
}
