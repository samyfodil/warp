package minimatch

import (
	"math"
	"math/rand/v2"
	"strconv"
)

// The brace expansion node's minimatch bundles (brace-expansion 2 over balanced-match), over code
// units.

// balanced is balanced-match: the first a…b pair in str, with what precedes, lies inside and follows.
type balance struct {
	start, end      int
	pre, body, post units
}

func balanced(a, b string, str units) (balance, bool) {
	au, bu := u(a), u(b)
	r, ok := braceRange(au, bu, str)
	if !ok {
		return balance{}, false
	}
	return balance{
		start: r[0],
		end:   r[1],
		pre:   str[:r[0]],
		body:  str[r[0]+len(au) : r[1]],
		post:  str[r[1]+len(bu):],
	}, true
}

func braceRange(a, b, str units) ([2]int, bool) {
	ai := indexOf(str, a, 0)
	bi := indexOf(str, b, ai+1)
	i := ai
	if ai < 0 || bi <= 0 {
		return [2]int{}, false
	}
	if equal(a, b) {
		return [2]int{ai, bi}, true
	}
	var begs []int
	left, right := len(str), 0
	var result [2]int
	found := false
	for i >= 0 && !found {
		if i == ai {
			begs = append(begs, i)
			ai = indexOf(str, a, i+1)
		} else if len(begs) == 1 {
			result = [2]int{begs[0], bi}
			begs = begs[:0]
			found = true
		} else {
			beg := begs[len(begs)-1]
			begs = begs[:len(begs)-1]
			if beg < left {
				left = beg
				right = bi
			}
			bi = indexOf(str, b, i+1)
		}
		if ai < bi && ai >= 0 {
			i = ai
		} else {
			i = bi
		}
	}
	if len(begs) > 0 {
		return [2]int{left, right}, true
	}
	return result, found
}

// The escapes brace-expansion hides escaped characters behind: NUL-delimited, with a random part,
// as it makes them.
var escSlash, escOpen, escClose, escComma, escPeriod = escToken("SLASH"), escToken("OPEN"), escToken("CLOSE"), escToken("COMMA"), escToken("PERIOD")

func escToken(name string) units {
	return u("\x00" + name + strconv.FormatFloat(rand.Float64(), 'g', -1, 64) + "\x00")
}

func escapeBraces(str units) units {
	str = replaceAll(str, u(`\\`), escSlash)
	str = replaceAll(str, u(`\{`), escOpen)
	str = replaceAll(str, u(`\}`), escClose)
	str = replaceAll(str, u(`\,`), escComma)
	return replaceAll(str, u(`\.`), escPeriod)
}

func unescapeBraces(str units) units {
	str = replaceAll(str, escSlash, u(`\`))
	str = replaceAll(str, escOpen, u("{"))
	str = replaceAll(str, escClose, u("}"))
	str = replaceAll(str, escComma, u(","))
	return replaceAll(str, escPeriod, u("."))
}

func parseCommaParts(str units) []units {
	if len(str) == 0 {
		return []units{{}}
	}
	m, ok := balanced("{", "}", str)
	if !ok {
		return splitUnits(str, ',')
	}
	p := splitUnits(m.pre, ',')
	p[len(p)-1] = cat(p[len(p)-1], u("{"), m.body, u("}"))
	postParts := parseCommaParts(m.post)
	if len(m.post) > 0 {
		p[len(p)-1] = cat(p[len(p)-1], postParts[0])
		p = append(p, postParts[1:]...)
	}
	return p
}

func expandTop(str units) []units {
	if len(str) == 0 {
		return nil
	}
	if hasPrefix(str, u("{}")) {
		str = cat(u(`\{\}`), str[2:])
	}
	out := expand(escapeBraces(str), true)
	for i := range out {
		out[i] = unescapeBraces(out[i])
	}
	return out
}

// isPadded is /^-?0\d/.
func isPadded(el units) bool {
	i := 0
	if i < len(el) && el[i] == '-' {
		i++
	}
	return i+1 < len(el) && el[i] == '0' && isDigit(el[i+1])
}

func isDigit(c uint16) bool { return c >= '0' && c <= '9' }

func isASCIILetter(c uint16) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// signedDigits matches /-?\d+/ at s[i:], returning where it ends (-1 for no match).
func signedDigits(s units, i int) int {
	if i < len(s) && s[i] == '-' {
		i++
	}
	j := i
	for j < len(s) && isDigit(s[j]) {
		j++
	}
	if j == i {
		return -1
	}
	return j
}

// isNumericSequence is /^-?\d+\.\.-?\d+(?:\.\.-?\d+)?$/.
func isNumericSequence(s units) bool {
	i := signedDigits(s, 0)
	if i < 0 || !hasPrefix(s[i:], u("..")) {
		return false
	}
	if i = signedDigits(s, i+2); i < 0 {
		return false
	}
	return optionalStep(s, i)
}

// isAlphaSequence is /^[a-zA-Z]\.\.[a-zA-Z](?:\.\.-?\d+)?$/.
func isAlphaSequence(s units) bool {
	if len(s) < 4 || !isASCIILetter(s[0]) || s[1] != '.' || s[2] != '.' || !isASCIILetter(s[3]) {
		return false
	}
	return optionalStep(s, 4)
}

func optionalStep(s units, i int) bool {
	if i == len(s) {
		return true
	}
	if !hasPrefix(s[i:], u("..")) {
		return false
	}
	j := signedDigits(s, i+2)
	return j == len(s)
}

// numeric is brace-expansion's: parseInt(str, 10) when that is str's number, else str's first code
// unit.
func numeric(str units) float64 {
	if n, ok := parseIntEqualsString(str); ok {
		return n
	}
	if len(str) == 0 {
		return math.NaN()
	}
	return float64(str[0])
}

// parseIntEqualsString is parseInt(str, 10) == str for the digit strings a sequence holds.
func parseIntEqualsString(str units) (float64, bool) {
	s := string(utf16ToASCII(str))
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func utf16ToASCII(s units) []byte {
	b := make([]byte, 0, len(s))
	for _, c := range s {
		if c >= 0x80 {
			return nil
		}
		b = append(b, byte(c))
	}
	return b
}

func embrace(str units) units { return cat(u("{"), str, u("}")) }

func expand(str units, isTop bool) []units {
	var expansions []units
	m, ok := balanced("{", "}", str)
	if !ok {
		return []units{str}
	}
	pre := m.pre
	post := []units{{}}
	if len(m.post) > 0 {
		post = expand(m.post, false)
	}
	if len(m.pre) > 0 && m.pre[len(m.pre)-1] == '$' {
		for _, p := range post {
			expansions = append(expansions, cat(pre, u("{"), m.body, u("}"), p))
		}
		return expansions
	}
	numSeq := isNumericSequence(m.body)
	alphaSeq := isAlphaSequence(m.body)
	isSequence := numSeq || alphaSeq
	isOptions := indexOf(m.body, u(","), 0) >= 0
	if !isSequence && !isOptions {
		if commaThenClose(m.post) {
			return expand(cat(m.pre, u("{"), m.body, escClose, m.post), false)
		}
		return []units{str}
	}
	var n []units
	if isSequence {
		n = splitOn(m.body, u(".."))
	} else {
		n = parseCommaParts(m.body)
		if len(n) == 1 {
			n = expand(n[0], false)
			for i := range n {
				n[i] = embrace(n[i])
			}
			if len(n) == 1 {
				out := make([]units, len(post))
				for i, p := range post {
					out[i] = cat(m.pre, n[0], p)
				}
				return out
			}
		}
	}
	var N []units
	if isSequence {
		x := numeric(n[0])
		y := numeric(n[1])
		width := max(len(n[0]), len(n[1]))
		incr := 1.0
		if len(n) == 3 {
			incr = math.Abs(numeric(n[2]))
		}
		test := func(i, y float64) bool { return i <= y }
		if y < x {
			incr *= -1
			test = func(i, y float64) bool { return i >= y }
		}
		pad := false
		for _, el := range n {
			if isPadded(el) {
				pad = true
			}
		}
		for i := x; test(i, y); i += incr {
			var c units
			if alphaSeq {
				c = units{uint16(int64(i))}
				if c[0] == '\\' {
					c = units{}
				}
			} else {
				c = u(numberString(i))
				if pad {
					if need := width - len(c); need > 0 {
						z := make(units, need)
						for k := range z {
							z[k] = '0'
						}
						if i < 0 {
							c = cat(u("-"), z, c[1:])
						} else {
							c = cat(z, c)
						}
					}
				}
			}
			N = append(N, c)
		}
	} else {
		for _, part := range n {
			N = append(N, expand(part, false)...)
		}
	}
	for _, a := range N {
		for _, p := range post {
			expansion := cat(pre, a, p)
			if !isTop || isSequence || len(expansion) > 0 {
				expansions = append(expansions, expansion)
			}
		}
	}
	return expansions
}

// commaThenClose is /,.*\}/.test(s): a comma, then a closing brace with no line terminator between.
func commaThenClose(s units) bool {
	for i, c := range s {
		if c != ',' {
			continue
		}
		for _, d := range s[i+1:] {
			if d == '}' {
				return true
			}
			if isLineTerminator(d) {
				break
			}
		}
	}
	return false
}

// numberString is Number::toString for the integers a sequence counts through.
func numberString(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return jsExponent(f)
}

func jsExponent(f float64) string {
	s := strconv.FormatFloat(f, 'e', -1, 64)
	mant, exp, _ := cutByte(s, 'e')
	if exp[0] == '+' {
		exp = exp[1:]
	}
	for len(exp) > 1 && exp[0] == '0' {
		exp = exp[1:]
	}
	if exp[0] == '-' {
		trimmed := exp[1:]
		for len(trimmed) > 1 && trimmed[0] == '0' {
			trimmed = trimmed[1:]
		}
		return mant + "e-" + trimmed
	}
	return mant + "e+" + exp
}

func cutByte(s string, c byte) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}
