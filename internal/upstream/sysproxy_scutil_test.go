package upstream

import "testing"

func TestParseScutilProxy(t *testing.T) {
	t.Run("prefers HTTPS over HTTP and SOCKS", func(t *testing.T) {
		raw := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
  }
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7892
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}`
		u := parseScutilProxy(raw)
		if u == nil || u.String() != "http://127.0.0.1:7892" {
			t.Fatalf("got %v, want http://127.0.0.1:7892", u)
		}
	})

	t.Run("falls back to SOCKS5 when HTTP/HTTPS disabled", func(t *testing.T) {
		raw := `<dictionary> {
  HTTPEnable : 0
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 0
  SOCKSEnable : 1
  SOCKSPort : 1080
  SOCKSProxy : ::1
}`
		u := parseScutilProxy(raw)
		if u == nil || u.String() != "socks5://[::1]:1080" {
			t.Fatalf("got %v, want socks5://[::1]:1080", u)
		}
	})

	t.Run("returns nil when all disabled", func(t *testing.T) {
		raw := `<dictionary> {
  HTTPEnable : 0
  HTTPSEnable : 0
  SOCKSEnable : 0
}`
		if u := parseScutilProxy(raw); u != nil {
			t.Fatalf("expected nil, got %v", u)
		}
	})
}
