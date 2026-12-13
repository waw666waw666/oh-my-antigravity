//go:build !windows

package upstream

import "testing"

func TestParseKDEKioslaverc(t *testing.T) {
	cfg1 := `[Proxy Settings]
ProxyType=1
httpsProxy=http://127.0.0.1 7890
httpProxy=http://127.0.0.1 7890
`
	u1 := parseKDEKioslaverc(cfg1)
	if u1 == nil || u1.String() != "http://127.0.0.1:7890" {
		t.Fatalf("expected http://127.0.0.1:7890, got %v", u1)
	}

	cfg2 := `[Proxy Settings]
ProxyType=1
socksProxy=socks5://127.0.0.1:10808
`
	u2 := parseKDEKioslaverc(cfg2)
	if u2 == nil || u2.String() != "socks5://127.0.0.1:10808" {
		t.Fatalf("expected socks5://127.0.0.1:10808, got %v", u2)
	}

	cfgDisabled := `[Proxy Settings]
ProxyType=0
httpsProxy=http://127.0.0.1:7890
`
	if got := parseKDEKioslaverc(cfgDisabled); got != nil {
		t.Fatalf("expected nil when ProxyType=0, got %v", got)
	}
}
