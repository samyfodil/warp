//go:build amd64 || arm64

package runtime

import (
	"strconv"
	"strings"
)

// bigArrLit builds a JS array literal `[0,1,2,...,n-1 mod 8]` source string — used to give a flat
// (non-nested) loop enough iterations for stable timing without an outer wrapper loop.
func bigArrLit(n int) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i := 0; i < n; i++ {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.Itoa(i % 8))
	}
	sb.WriteByte(']')
	return sb.String()
}

const xbenchR = 3000 // runs per timing block
