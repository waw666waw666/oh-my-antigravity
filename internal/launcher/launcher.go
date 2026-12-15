package launcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"agy-unlocker/internal/config"
	"agy-unlocker/internal/vault"
)

func Launch(exePath, proxyURL, caCertPath string, settings config.Settings) error {
	cleanExe := resolveLaunchPath(strings.TrimSpace(exePath))
	if cleanExe == "" {
		return errors.New("未找到客户端主程序，请手动指定客户端路径")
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

// BuildShellExports returns POSIX shell export commands for manual launch (e.g. --proxy-only on Linux).
func BuildShellExports(proxyURL, caCertPath string, settings config.Settings) []string {
	q := func(v string) string {
		return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'"
	}
	lines := []string{
		"export " + vault.S(vault.KEnvProxy) + "=" + q(proxyURL),
		"export " + vault.S(vault.KEnvNoProxy) + "=" + q(vault.S(vault.KValNoProxy)),
	}
	if settings.CompatChannel {
		lines = append(lines, "export "+vault.S(vault.KEnvNoAICode)+"='0'")
	}
	if settings.RelaxedCert {
		lines = append(lines, "export "+vault.S(vault.KEnvStrictSSL)+"='false'")
	} else {
		lines = append(lines, "export "+vault.S(vault.KEnvCA)+"="+q(caCertPath))
	}
	return lines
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

	wslEnabled := runtime.GOOS == "windows" && settings.WSLCompat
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
		if wslEnabled && strings.EqualFold(key, "WSLENV") {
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
	if wslEnabled {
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
