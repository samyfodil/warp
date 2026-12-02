//go:build unix

package mem

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func vmRSS(t *testing.T) uintptr {
	t.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Skipf("no /proc/self/status: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			break
		}
		kb, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			break
		}
		return uintptr(kb) * 1024
	}
	t.Skip("VmRSS not reported")
	return 0
}
