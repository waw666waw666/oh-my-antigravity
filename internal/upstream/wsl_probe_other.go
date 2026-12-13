//go:build !windows

package upstream

import "time"

// ProbeWSLGatewayIP is a Windows-only helper and returns empty on non-Windows platforms.
func ProbeWSLGatewayIP(_ string, _ time.Duration) string {
	return ""
}
