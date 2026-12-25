package net

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

// TestIPTestsMatchNode checks isIPv4 and isIPv6 against internal/net's own regexps (their sources,
// which Go's syntax reads alike) on addresses built from groups, IPv4 addresses, "::" and zones, and
// on strings of their characters.
func TestIPTestsMatchNode(t *testing.T) {
	v4, v6 := regexp.MustCompile(ipv4Source), regexp.MustCompile(ipv6Source)
	rnd := rand.New(rand.NewSource(1))
	pick := func(s ...string) string { return s[rnd.Intn(len(s))] }
	piece := func() string {
		switch rnd.Intn(8) {
		case 0:
			return strings.Join([]string{pick("1", "255", "256", "01", "0"), pick("2", "34"), pick("3", "999"), pick("4", "")}, ".")
		case 1:
			return ""
		case 2:
			return pick("12345", "g", "0000", "fFfF")
		}
		return pick("0", "a", "1f", "abc", "ABCD", "9")
	}
	check := func(s string) {
		if got, want := isIPv4(s), v4.MatchString(s); got != want {
			t.Fatalf("isIPv4(%q) = %v, IPv4Reg %v", s, got, want)
		}
		if got, want := isIPv6(s), v6.MatchString(s); got != want {
			t.Fatalf("isIPv6(%q) = %v, IPv6Reg %v", s, got, want)
		}
	}
	for i := 0; i < 300000; i++ {
		n := rnd.Intn(10)
		parts := make([]string, n)
		for j := range parts {
			parts[j] = piece()
		}
		s := strings.Join(parts, ":")
		if rnd.Intn(3) == 0 {
			s = pick("", ":", "::") + s + pick("", ":", "::")
		}
		if rnd.Intn(4) == 0 {
			s += "%" + pick("", "eth0", "a-b.c:d", "a_b", "%", "x%y")
		}
		check(s)
		b := make([]byte, rnd.Intn(16))
		for j := range b {
			b[j] = "0123456789abcdefABCDEFgz:.%-\n"[rnd.Intn(29)]
		}
		check(string(b))
	}
}
