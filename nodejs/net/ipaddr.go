package net

import (
	"regexp"
	"strconv"
	"strings"
)

// internal/net's IPv6Reg, which isIPv6 tests: eight groups of hex digits, or fewer around one "::",
// the last two of them an IPv4 address in the forms that allow one, then an optional "%zone".
var ipv6Reg = func() *regexp.Regexp {
	const seg = `(?:[0-9a-fA-F]{1,4})`
	const v4 = `(?:(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9][0-9]|[0-9])\.){3}(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9][0-9]|[0-9])`
	return regexp.MustCompile(`^(?:` +
		`(?:` + seg + `:){7}(?:` + seg + `|:)|` +
		`(?:` + seg + `:){6}(?:` + v4 + `|:` + seg + `|:)|` +
		`(?:` + seg + `:){5}(?::` + v4 + `|(?::` + seg + `){1,2}|:)|` +
		`(?:` + seg + `:){4}(?:(?::` + seg + `){0,1}:` + v4 + `|(?::` + seg + `){1,3}|:)|` +
		`(?:` + seg + `:){3}(?:(?::` + seg + `){0,2}:` + v4 + `|(?::` + seg + `){1,4}|:)|` +
		`(?:` + seg + `:){2}(?:(?::` + seg + `){0,3}:` + v4 + `|(?::` + seg + `){1,5}|:)|` +
		`(?:` + seg + `:){1}(?:(?::` + seg + `){0,4}:` + v4 + `|(?::` + seg + `){1,6}|:)|` +
		`(?::(?:(?::` + seg + `){0,5}:` + v4 + `|(?::` + seg + `){1,7}|:))` +
		`)(?:%[0-9a-zA-Z.:\-]{1,})?$`)
}()

// ipVersion is internal/net's isIP(s) of a string: 4, 6, or 0 when s is neither address.
func ipVersion(s string) int {
	if isIPv4(s) {
		return 4
	}
	if strings.IndexByte(s, ':') >= 0 && ipv6Reg.MatchString(s) {
		return 6
	}
	return 0
}

// isIPv4 is internal/net's IPv4Reg test: four decimal numbers to 255, dotted, with no leading zeros.
func isIPv4(s string) bool {
	for part := 0; part < 4; part++ {
		if part > 0 {
			if s == "" || s[0] != '.' {
				return false
			}
			s = s[1:]
		}
		n, i := 0, 0
		for ; i < len(s) && i < 3 && s[i] >= '0' && s[i] <= '9'; i++ {
			n = n*10 + int(s[i]-'0')
		}
		if i == 0 || (i > 1 && s[0] == '0') || n > 255 {
			return false
		}
		s = s[i:]
	}
	return s == ""
}

// bracketed is internal/dns/utils' IPv6RE, /^\[([^[\]]*)\]/, matched against s: what the brackets
// hold.
func bracketed(s string) (string, bool) {
	if !strings.HasPrefix(s, "[") {
		return "", false
	}
	i := strings.IndexAny(s[1:], "[]")
	if i < 0 || s[1+i] != ']' {
		return "", false
	}
	return s[1 : 1+i], true
}

// addrSplit is internal/dns/utils' addrSplitRE, /(^.+?)(?::(\d+))?$/, matched against s: the
// address, and the port's digits ("" when it has none). A line terminator anywhere fails it.
func addrSplit(s string) (addr, port string, ok bool) {
	if s == "" || strings.ContainsAny(s, "\n\r  ") {
		return "", "", false
	}
	if i := strings.LastIndexByte(s, ':'); i > 0 && i < len(s)-1 && digitsOnly(s[i+1:]) {
		return s[:i], s[i+1:], true
	}
	return s, "", true
}

func digitsOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parseDigits is NumberParseInt of a string of decimal digits.
func parseDigits(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}
