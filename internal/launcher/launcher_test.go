package launcher

import (
	"strings"
	"testing"

	"agy-unlocker/internal/config"
	"agy-unlocker/internal/vault"
)

func envToMap(env []string) (map[string]string, map[string]int) {
	m := make(map[string]string, len(env))
	counts := make(map[string]int, len(env))
	for _, kv := range env {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		k := kv[:idx]
		counts[strings.ToUpper(k)]++
		m[k] = kv[idx+1:]
	}
	return m, counts
}

func TestBuildChildEnvWSLCompat(t *testing.T) {
	base := []string{
		"PATH=C:\\Windows\\System32",
		"WslEnv=WT_SESSION:AGY_CA_CERT/u:FOO/p",
	}

	// Case 1: WSLCompat + Standard CA + CompatChannel
	cfg1 := config.DefaultSettings()
	cfg1.WSLCompat = true
	cfg1.RelaxedCert = false
	cfg1.CompatChannel = true
	out1 := buildChildEnv(base, "http://172.22.48.1:50100", `C:\Data\certs\ca.crt`, cfg1)
	m1, c1 := envToMap(out1)

	if c1["WSLENV"] != 1 {
		t.Fatalf("expected single WSLENV key, got count=%d", c1["WSLENV"])
	}
	wslEnv := m1["WSLENV"]
	if !strings.HasPrefix(wslEnv, "WT_SESSION:FOO/p:") {
		t.Fatalf("expected user WSLENV entries preserved first, got %q", wslEnv)
	}
	for _, want := range []string{
		vault.S(vault.KEnvProxy) + "/u",
		vault.S(vault.KEnvNoProxy) + "/u",
		vault.S(vault.KEnvNoAICode) + "/u",
		vault.S(vault.KEnvCA) + "/pu",
	} {
		if !strings.Contains(wslEnv, want) {
			t.Fatalf("expected WSLENV %q to contain %q", wslEnv, want)
		}
	}
	if strings.Contains(wslEnv, vault.S(vault.KEnvCA)+"/u:") || strings.HasSuffix(wslEnv, vault.S(vault.KEnvCA)+"/u") {
		t.Fatalf("expected stale AGY_CA_CERT/u replaced with /pu, got %q", wslEnv)
	}

	// Case 2: WSLCompat + RelaxedCert + CompatChannel=false
	cfg2 := config.DefaultSettings()
	cfg2.WSLCompat = true
	cfg2.RelaxedCert = true
	cfg2.CompatChannel = false
	out2 := buildChildEnv([]string{"PATH=C:\\Windows"}, "http://127.0.0.1:50100", `C:\Data\certs\ca.crt`, cfg2)
	m2, _ := envToMap(out2)
	wslEnv2 := m2["WSLENV"]
	if !strings.Contains(wslEnv2, vault.S(vault.KEnvStrictSSL)+"/u") {
		t.Fatalf("expected strict-ssl in WSLENV, got %q", wslEnv2)
	}
	if strings.Contains(wslEnv2, vault.S(vault.KEnvCA)) || strings.Contains(wslEnv2, vault.S(vault.KEnvNoAICode)) {
		t.Fatalf("unexpected CA/NoAICode in WSLENV: %q", wslEnv2)
	}

	// Case 3: WSLCompat disabled keeps existing WSLENV untouched
	cfg3 := config.DefaultSettings()
	cfg3.WSLCompat = false
	out3 := buildChildEnv([]string{"WSLENV=CUSTOM/u"}, "http://127.0.0.1:50100", `C:\Data\certs\ca.crt`, cfg3)
	m3, _ := envToMap(out3)
	if m3["WSLENV"] != "CUSTOM/u" {
		t.Fatalf("expected untouched WSLENV=CUSTOM/u, got %q", m3["WSLENV"])
	}

	// Case 4: Non-ASCII and spaces in Windows CA cert path preserved intact with /pu
	cfg4 := config.DefaultSettings()
	cfg4.WSLCompat = true
	cfg4.RelaxedCert = false
	nonASCIIPath := `D:\用户 目录\Agy Launcher\certs\ca.crt`
	out4 := buildChildEnv([]string{"PATH=C:\\Windows"}, "http://172.25.0.1:50100", nonASCIIPath, cfg4)
	m4, _ := envToMap(out4)
	if m4[vault.S(vault.KEnvCA)] != nonASCIIPath {
		t.Fatalf("expected CA path %q, got %q", nonASCIIPath, m4[vault.S(vault.KEnvCA)])
	}
	if !strings.Contains(m4["WSLENV"], vault.S(vault.KEnvCA)+"/pu") {
		t.Fatalf("expected /pu translation in WSLENV, got %q", m4["WSLENV"])
	}
}
