package net

import (
	"strconv"
	"strings"
)

// ipVersion is internal/net's isIP(s) of a string: 4, 6, or 0 when s is neither address.
func ipVersion(s string) int {
	if isIPv4(s) {
		return 4
	}
	if isIPv6(s) {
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

// isIPv6 is internal/net's IPv6Reg test: groups of one to four hex digits split by colons, an IPv4
// address standing for the last two, eight groups in all or, around a single "::", at most seven,
// then an optional "%" and a zone of letters, digits, '-', '.' and ':'.
func isIPv6(s string) bool {
	if i := strings.IndexByte(s, '%'); i >= 0 {
		zone := s[i+1:]
		if zone == "" {
			return false
		}
		for j := 0; j < len(zone); j++ {
			if c := zone[j]; !isAlnum(c) && c != '-' && c != '.' && c != ':' {
				return false
			}
		}
		s = s[:i]
	}
	if i := strings.Index(s, "::"); i >= 0 {
		head, ok := v6Groups(s[:i], false)
		if !ok {
			return false
		}
		tail, ok := v6Groups(s[i+2:], true)
		return ok && head+tail <= 7
	}
	n, ok := v6Groups(s, true)
	return ok && n == 8
}

// v6Groups counts the groups of s, hex groups split by colons, the last an IPv4 address of two
// groups when v4 allows one; none for "".
func v6Groups(s string, v4 bool) (int, bool) {
	if s == "" {
		return 0, true
	}
	for n := 0; ; n++ {
		i := strings.IndexByte(s, ':')
		if i < 0 {
			if v4 && isIPv4(s) {
				return n + 2, true
			}
			return n + 1, isHexGroup(s)
		}
		if !isHexGroup(s[:i]) {
			return 0, false
		}
		s = s[i+1:]
	}
}

func isHexGroup(s string) bool {
	if len(s) == 0 || len(s) > 4 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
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
