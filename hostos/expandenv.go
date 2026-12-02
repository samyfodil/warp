package hostos

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// ExpandEnvironmentStrings is Windows' ExpandEnvironmentStrings over env, an environment as Environ
// lists it: each %name% that names a variable of env, its case ignored, is that variable's value.
// A % that starts no such name is itself, and the scan goes on from the % that ended the name.
func ExpandEnvironmentStrings(s string, env []string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(s, '%')
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		j := strings.IndexByte(s[i+1:], '%')
		if j < 0 {
			b.WriteString(s[i:])
			return b.String()
		}
		end := i + 1 + j
		if v, ok := lookupEnvFold(env, s[i+1:end]); ok {
			b.WriteString(v)
			s = s[end+1:]
			continue
		}
		b.WriteString(s[i:end])
		s = s[end:]
	}
}

// lookupEnvFold is the value of variable name in env, the names compared as Windows compares them,
// without case. A Windows name may start with = (the =C: of a drive's directory).
func lookupEnvFold(env []string, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	for _, kv := range env {
		if kv == "" {
			continue
		}
		eq := strings.IndexByte(kv[1:], '=') + 1
		if eq > 0 && sameFold(kv[:eq], name) {
			return kv[eq+1:], true
		}
	}
	return "", false
}

// sameFold compares a and b by their characters' uppercase, as Windows does; a byte that is no
// UTF-8 (a WTF-8 surrogate's) matches only itself.
func sameFold(a, b string) bool {
	for a != "" && b != "" {
		ca, na := utf8.DecodeRuneInString(a)
		cb, nb := utf8.DecodeRuneInString(b)
		switch {
		case ca == utf8.RuneError && na == 1 || cb == utf8.RuneError && nb == 1:
			if a[0] != b[0] {
				return false
			}
			na, nb = 1, 1
		case upcase(ca) != upcase(cb):
			return false
		}
		a, b = a[na:], b[nb:]
	}
	return a == b
}

// upcase is a character's uppercase in Windows' case-insensitive comparisons
// (RtlUpcaseUnicodeChar), which map UTF-16 units by the system's own table.
func upcase(c rune) rune {
	if c > 0xFFFF {
		return c
	}
	i := sort.Search(len(upcaseTable), func(i int) bool { return rune(upcaseTable[i][0]) >= c })
	if i < len(upcaseTable) && rune(upcaseTable[i][0]) == c {
		return rune(upcaseTable[i][1])
	}
	return c
}
