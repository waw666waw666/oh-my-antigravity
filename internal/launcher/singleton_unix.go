//go:build !windows

package launcher

import (
	"strconv"
	"strings"
)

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
