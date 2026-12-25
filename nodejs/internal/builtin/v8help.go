package builtin

import (
	"math"
	"runtime"
	"strconv"
	"strings"
)

// engineView is V8's flags at a moment: set's values over the table's, at the start or once V8 is
// initialized (init).
type engineView struct {
	set  map[string]any
	init bool
}

// text is f as V8's help prints its value (operator<< of a Flag).
func (v engineView) text(f engineFlag) string {
	x, ok := v.set[f.name]
	if !ok {
		if v.init {
			return f.init
		}
		return f.start
	}
	switch x := x.(type) {
	case bool:
		if f.typ == "maybe_bool" {
			return "--" + f.name + "=" + strconv.FormatBool(x)
		}
		if x {
			return "--" + f.name
		}
		return "--no-" + f.name
	case int64:
		return "--" + f.name + "=" + strconv.FormatInt(x, 10)
	case uint64:
		return "--" + f.name + "=" + strconv.FormatUint(x, 10)
	case float64:
		return "--" + f.name + "=" + cDouble(x)
	case string:
		return "--" + f.name + "=" + stdQuoted(x)
	}
	return ""
}

// value is the value of the flag name, typed as EngineFlag's (nil for a maybe_bool unset).
func (v engineView) value(name string) any {
	if x, ok := v.set[name]; ok {
		return x
	}
	f, ok := engineFlagNamed(name)
	if !ok {
		return nil
	}
	if v.init {
		return f.parse(f.init)
	}
	return f.parse(f.start)
}

// parse is the value V8's help prints as text.
func (f engineFlag) parse(text string) any {
	if f.typ == "bool" {
		return text == "--"+f.name
	}
	s := strings.TrimPrefix(text, "--"+f.name+"=")
	switch f.typ {
	case "maybe_bool":
		if s == "unset" {
			return nil
		}
		return s == "true"
	case "int":
		n, _ := strconv.ParseInt(s, 10, 64)
		return n
	case "uint", "uint64", "size_t":
		n, _ := strconv.ParseUint(s, 10, 64)
		return n
	case "float":
		n, _ := strconv.ParseFloat(s, 64)
		return n
	}
	return stdUnquoted(s)
}

// engineHelp is V8's FlagList::PrintHelp: the CPU features V8 probed with probe's flags
// (CpuFeatures::PrintFeatures), the syntax, then each flag with its comment, its type and its value
// in v.
func engineHelp(v, probe engineView) string {
	var b strings.Builder
	b.WriteString(engineCPUFeatures(probe))
	b.WriteString("The following syntax for options is accepted (both '-' and '--' are ok):\n" +
		"  --flag        (bool flags only)\n" +
		"  --no-flag     (bool flags only)\n" +
		"  --flag=value  (non-bool flags only, no spaces around '=')\n" +
		"  --flag value  (non-bool flags only)\n" +
		"  --            (captures all remaining args in JavaScript)\n\n" +
		"Options:\n")
	for _, f := range engineFlagList() {
		b.WriteString("  --" + f.name + " (" + f.comment + ")\n        type: " + f.typ + "  default: " + v.text(f) + "\n")
	}
	return b.String()
}

// cDouble is a double as a C++ stream writes it by default: %g with 6 significant digits.
func cDouble(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	return strconv.FormatFloat(x, 'g', 6, 64)
}

// stdQuoted is std::quoted(s): s in double quotes, a quote or a backslash in it escaped by a
// backslash.
func stdQuoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// stdUnquoted is the string stdQuoted wrote as s.
func stdUnquoted(s string) string {
	s = strings.TrimSuffix(strings.TrimPrefix(s, `"`), `"`)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// CStdio is s as the C library writes it to stdout or stderr, as node and V8 print what they print
// before any JavaScript runs: in text mode on Windows, each \n as \r\n.
func CStdio(s string) []byte {
	if runtime.GOOS == "windows" {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return []byte(s)
}
