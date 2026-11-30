package value

import (
	"strconv"
	"strings"
)

// keptDigits is how many significant digits ParseFloat hands strconv for a longer decimal: a
// binary64 halfway point has at most 767, so these plus a sticky digit for a nonzero tail round as
// all of them do, and strconv's decimal holds 800.
const keptDigits = 780

// ParseFloat is strconv.ParseFloat(s, 64), correctly rounded at any length. strconv keeps the first
// 800 digits of a decimal without a point and takes the point to follow them, so a longer integer
// part reads as 10**(its length-800) too small.
func ParseFloat(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if len(s) <= 800 {
		return f, err
	}
	short, ok := shortDecimal(s)
	if !ok {
		return f, err
	}
	f, err = strconv.ParseFloat(short, 64)
	if ne, isNum := err.(*strconv.NumError); isNum {
		ne.Num = s
	}
	return f, err
}

// shortDecimal is the decimal s, [+-]digits[.digits][(e|E)[+-]digits], as [-]0.<at most keptDigits+1
// digits>e<exponent> with the same value as far as rounding to binary64 can tell; false when s is
// not one.
func shortDecimal(s string) (string, bool) {
	i := 0
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	var digits []byte
	intLen := 0 // significant digits before the point, the dropped ones included
	lead := 0   // zeros between the point and the first significant digit
	point, sticky, seen := false, false, false
	for ; i < len(s); i++ {
		c := s[i]
		if c == '.' && !point {
			point = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		seen = true
		if len(digits) == 0 && c == '0' {
			if point {
				lead++
			}
			continue
		}
		if !point {
			intLen++
		}
		if len(digits) < keptDigits {
			digits = append(digits, c)
		} else if c != '0' {
			sticky = true
		}
	}
	if !seen {
		return "", false
	}
	e := int64(0)
	if i < len(s) {
		if s[i] != 'e' && s[i] != 'E' {
			return "", false
		}
		i++
		eneg := false
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			eneg = s[i] == '-'
			i++
		}
		if i == len(s) {
			return "", false
		}
		for ; i < len(s); i++ {
			c := s[i]
			if c < '0' || c > '9' {
				return "", false
			}
			if e < 1<<40 {
				e = e*10 + int64(c-'0')
			}
		}
		if eneg {
			e = -e
		}
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	if len(digits) == 0 {
		b.WriteString("0")
		return b.String(), true
	}
	b.WriteString("0.")
	b.Write(digits)
	if sticky {
		b.WriteByte('1')
	}
	b.WriteByte('e')
	b.WriteString(strconv.FormatInt(int64(intLen-lead)+e, 10))
	return b.String(), true
}
