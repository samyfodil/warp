package minimatch

import "github.com/samyfodil/warp/internal/wtf8"

// units is a string as JS sees it: UTF-16 code units.
type units = []uint16

func u(s string) units { return wtf8.Decode(s) }

func cat(parts ...units) units {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make(units, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func equal(a, b units) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func is(a units, s string) bool { return equal(a, u(s)) }

func hasPrefix(s, p units) bool { return len(s) >= len(p) && equal(s[:len(p)], p) }

func hasSuffix(s, p units) bool { return len(s) >= len(p) && equal(s[len(s)-len(p):], p) }

// indexOf is String.prototype.indexOf(sub, from).
func indexOf(s, sub units, from int) int {
	if from < 0 {
		from = 0
	}
	for i := from; i+len(sub) <= len(s); i++ {
		if equal(s[i:i+len(sub)], sub) {
			return i
		}
	}
	return -1
}

func contains(s units, c uint16) bool {
	for _, x := range s {
		if x == c {
			return true
		}
	}
	return false
}

// replaceAll is s.split(old).join(new).
func replaceAll(s, old, repl units) units {
	return joinUnits(splitOn(s, old), repl)
}

// splitOn is s.split(sep) for a non-empty sep.
func splitOn(s, sep units) []units {
	var out []units
	start := 0
	for {
		i := indexOf(s, sep, start)
		if i < 0 {
			return append(out, s[start:])
		}
		out = append(out, s[start:i])
		start = i + len(sep)
	}
}

func splitUnits(s units, c uint16) []units { return splitOn(s, units{c}) }

func joinUnits(parts []units, sep units) units {
	var out units
	for i, p := range parts {
		if i > 0 {
			out = append(out, sep...)
		}
		out = append(out, p...)
	}
	if out == nil {
		out = units{}
	}
	return out
}

// isLineTerminator is what a regular expression's . never matches.
func isLineTerminator(c uint16) bool { return c == '\n' || c == '\r' || c == 0x2028 || c == 0x2029 }

// isWhitespace is a regular expression's \s.
func isWhitespace(c uint16) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return c >= 0x2000 && c <= 0x200a
}

// regExpEscape is s.replace(/[-[\]{}()*+?.,\\^$|#\s]/g, "\\$&").
func regExpEscape(s units) units {
	var out units
	for _, c := range s {
		switch c {
		case '-', '[', ']', '{', '}', '(', ')', '*', '+', '?', '.', ',', '\\', '^', '$', '|', '#':
			out = append(out, '\\')
		default:
			if isWhitespace(c) {
				out = append(out, '\\')
			}
		}
		out = append(out, c)
	}
	if out == nil {
		out = units{}
	}
	return out
}

// braceEscape is s.replace(/[[\]\\-]/g, "\\$&").
func braceEscape(s units) units {
	var out units
	for _, c := range s {
		if c == '[' || c == ']' || c == '\\' || c == '-' {
			out = append(out, '\\')
		}
		out = append(out, c)
	}
	return out
}

// unescape is minimatch's unescape: [x] and (unless windowsPathsNoEscape) \x made x.
func unescape(s units, windowsPathsNoEscape bool) units {
	bracket := func(s units, i int) bool {
		return i+2 < len(s) && s[i] == '[' && s[i+1] != '/' && s[i+1] != '\\' && s[i+2] == ']'
	}
	if windowsPathsNoEscape {
		// s.replace(/\[([^\/\\])\]/g, "$1")
		var out units
		for i := 0; i < len(s); {
			if bracket(s, i) {
				out = append(out, s[i+1])
				i += 3
				continue
			}
			out = append(out, s[i])
			i++
		}
		return orEmpty(out)
	}
	// s.replace(/((?!\\).|^)\[([^\/\\])\]/g, "$1$2")
	var out units
	for i := 0; i < len(s); {
		if c := s[i]; c != '\\' && !isLineTerminator(c) && bracket(s, i+1) {
			out = append(out, c, s[i+2])
			i += 4
			continue
		}
		if i == 0 && bracket(s, 0) {
			out = append(out, s[1])
			i += 3
			continue
		}
		out = append(out, s[i])
		i++
	}
	// .replace(/\\([^\/])/g, "$1")
	s = out
	out = nil
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] != '/' {
			out = append(out, s[i+1])
			i += 2
			continue
		}
		out = append(out, s[i])
		i++
	}
	return orEmpty(out)
}

func orEmpty(s units) units {
	if s == nil {
		return units{}
	}
	return s
}

// globMagic is /[?*]|[+@!]\(.*?\)|\[|\]/.test(s).
func globMagic(s units) bool {
	for i, c := range s {
		switch c {
		case '?', '*', '[', ']':
			return true
		case '+', '@', '!':
			if i+1 < len(s) && s[i+1] == '(' {
				for _, d := range s[i+2:] {
					if d == ')' {
						return true
					}
					if isLineTerminator(d) {
						break
					}
				}
			}
		}
	}
	return false
}

// isDrive is /^[a-z]:/i, and exact /^[a-z]:$/i.
func isDrive(s units, exact bool) bool {
	if len(s) < 2 || !isASCIILetter(s[0]) || s[1] != ':' {
		return false
	}
	return !exact || len(s) == 2
}
