package launcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"agy-unlocker/internal/config"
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

func Launch(exePath, proxyURL, caCertPath string, settings config.Settings) error {
	cleanExe := strings.TrimSpace(exePath)
	if cleanExe == "" {
		return errors.New("未找到客户端主程序，请点击“浏览”手动指定")
	}
	info, err := os.Stat(cleanExe)
	if err != nil || info.IsDir() {
		return fmt.Errorf("程序路径无效，请重新选择")
	}

	env := buildChildEnv(os.Environ(), proxyURL, caCertPath, settings)
	cmd := exec.Command(cleanExe)
	cmd.Dir = filepath.Dir(cleanExe)
	cmd.Env = env
	return cmd.Start()
}

func buildChildEnv(baseEnv []string, proxyURL, caCertPath string, settings config.Settings) []string {
	kProxy := vault.S(vault.KEnvProxy)
	kCA := vault.S(vault.KEnvCA)
	kStrict := vault.S(vault.KEnvStrictSSL)
	kNoAI := vault.S(vault.KEnvNoAICode)
	kNoProxy := vault.S(vault.KEnvNoProxy)

	managed := map[string]bool{
		strings.ToUpper(kProxy):   true,
		strings.ToUpper(kCA):      true,
		strings.ToUpper(kStrict):  true,
		strings.ToUpper(kNoAI):    true,
		strings.ToUpper(kNoProxy): true,
	}

	out := make([]string, 0, len(baseEnv)+6)
	var existingWSLENV string
	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		key := kv[:idx]
		if managed[strings.ToUpper(key)] {
			continue
		}
		if settings.WSLCompat && strings.EqualFold(key, "WSLENV") {
			existingWSLENV = kv[idx+1:]
			continue
		}
		out = append(out, kv)
	}

	out = append(out,
		kProxy+"="+proxyURL,
		kNoProxy+"="+vault.S(vault.KValNoProxy),
	)
	wslRequired := []string{kProxy + "/u", kNoProxy + "/u"}
	if settings.CompatChannel {
		out = append(out, kNoAI+"=0")
		wslRequired = append(wslRequired, kNoAI+"/u")
	}
	if settings.RelaxedCert {
		out = append(out, kStrict+"=false")
		wslRequired = append(wslRequired, kStrict+"/u")
	} else {
		out = append(out, kCA+"="+caCertPath)
		wslRequired = append(wslRequired, kCA+"/pu")
	}
	if settings.WSLCompat {
		out = append(out, "WSLENV="+mergeWSLEnv(existingWSLENV, wslRequired))
	}
	return out
}

func mergeWSLEnv(existing string, required []string) string {
	reqBases := make(map[string]bool, len(required))
	for _, entry := range required {
		reqBases[wslVarBase(entry)] = true
	}

	seen := make(map[string]bool)
	var merged []string
	for _, raw := range strings.Split(existing, ":") {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		base := wslVarBase(entry)
		if reqBases[base] || seen[base] {
			continue
		}
		seen[base] = true
		merged = append(merged, entry)
	}
	for _, entry := range required {
		base := wslVarBase(entry)
		if !seen[base] {
			seen[base] = true
			merged = append(merged, entry)
		}
	}
	return strings.Join(merged, ":")
}

func wslVarBase(entry string) string {
	if idx := strings.IndexByte(entry, '/'); idx >= 0 {
		return strings.ToUpper(strings.TrimSpace(entry[:idx]))
	}
	return strings.ToUpper(strings.TrimSpace(entry))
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
