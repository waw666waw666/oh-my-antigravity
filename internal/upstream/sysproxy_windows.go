//go:build windows

package upstream

import (
	"net/url"
	"syscall"
	"unsafe"
)

var (
	modWinHTTP  = syscall.NewLazyDLL("winhttp.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetIEProxyConfig = modWinHTTP.NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	procGlobalFree       = modKernel32.NewProc("GlobalFree")
)

type winHTTPCurrentUserIEProxyConfig struct {
	AutoDetect    int32
	AutoConfigURL *uint16
	Proxy         *uint16
	ProxyBypass   *uint16
}

func systemProxySourceName() string {
	return "Windows 系统代理"
}

// ReadSystemProxy queries Windows WinHTTP current-user proxy settings.
func ReadSystemProxy() *url.URL {
	var cfg winHTTPCurrentUserIEProxyConfig
	ret, _, _ := procGetIEProxyConfig.Call(uintptr(unsafe.Pointer(&cfg)))
	defer func() {
		if cfg.AutoConfigURL != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.AutoConfigURL)))
		}
		if cfg.Proxy != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.Proxy)))
		}
		if cfg.ProxyBypass != nil {
			procGlobalFree.Call(uintptr(unsafe.Pointer(cfg.ProxyBypass)))
		}
	}()
	if ret == 0 || cfg.Proxy == nil {
		return nil
	}
	raw := utf16PtrToString(cfg.Proxy)
	return parseProxySpec(raw)
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	end := unsafe.Pointer(p)
	n := 0
	for *(*uint16)(end) != 0 && n < 4096 {
		end = unsafe.Pointer(uintptr(end) + 2)
		n++
	}
	slice := unsafe.Slice(p, n)
	return syscall.UTF16ToString(slice)
}
