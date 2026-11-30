package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/unicodedb"
)

// isIdentifier is str.isidentifier: XID_Start or '_', then XID_Continue.
func isIdentifier(s string) bool {
	rs := runes(s)
	if len(rs) == 0 || !(rs[0] == '_' || unicodedb.IsXIDStart(rs[0])) {
		return false
	}
	for _, c := range rs[1:] {
		if !unicodedb.IsXIDContinue(c) {
			return false
		}
	}
	return true
}

// numericText is _PyUnicode_TransformDecimalAndSpaceToASCII: Unicode whitespace becomes a space and
// a decimal digit its ASCII digit, so int() and float() parse them; any other non-ASCII character
// becomes '?', which no number parses.
func numericText(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	for _, c := range runes(s) {
		switch d, ok := unicodedb.Decimal(c); {
		case c < 0x80:
			b.WriteRune(c)
		case unicodedb.IsSpace(c):
			b.WriteByte(' ')
		case ok:
			b.WriteByte(byte('0' + d))
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}
