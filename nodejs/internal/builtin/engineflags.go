package builtin

import (
	"encoding/json"
	"maps"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// V8's flags as node hands them on (V8 FlagList::SetFlagsFromCommandLine with remove_flags): the
// flags of the V8 node 23.11.1 embeds (v8flags_<arch>.json, which v8flags.gen.js writes), parsed
// as V8 parses them, with its messages. The values warp's engine takes are EngineFlag's.

// linuxOnlyEngineFlags are the V8 flags it defines under V8_OS_LINUX (Android's too), whatever the
// architecture (flag-definitions.h).
var linuxOnlyEngineFlags = map[string]bool{"multi-mapped-mock-allocator": true}

// arm64OnlyEngineFlags are the flags V8 defines for V8_TARGET_ARCH_ARM64 alone.
var arm64OnlyEngineFlags = map[string]bool{"sim-abort-on-bad-auth": true}

// engineFlagTypes are the V8 flags by name and type ("bool", "maybe_bool", "int", "uint",
// "uint64", "float", "size_t", "string").
var engineFlagTypes = sync.OnceValue(func() map[string]string {
	var table struct {
		Flags [][2]string `json:"flags"`
	}
	types := map[string]string{}
	if err := json.Unmarshal(v8FlagsJSON, &table); err != nil {
		return types
	}
	linux := runtime.GOOS == "linux" || runtime.GOOS == "android"
	for _, f := range table.Flags {
		if linuxOnlyEngineFlags[f[0]] && !linux || arm64OnlyEngineFlags[f[0]] && runtime.GOARCH != "arm64" {
			continue
		}
		types[f[0]] = f[1]
	}
	maps.Copy(types, archEngineFlags)
	return types
})

// engineFlagName is V8's FindFlagByName: a name with `_` for `-`.
func engineFlagName(name string) string { return strings.ReplaceAll(name, "_", "-") }

// splitEngineArg is V8's SplitArgument: an argument's flag name, its value after `=` (set says
// whether there is one) and whether a no or no- before the name negates it. ok is false for an
// argument that is no flag.
func splitEngineArg(arg string) (name, value string, set, negated, ok bool) {
	if arg == "" || arg[0] != '-' {
		return "", "", false, false, false
	}
	arg = arg[1:]
	if strings.HasPrefix(arg, "-") {
		arg = arg[1:]
	}
	if strings.HasPrefix(arg, "no") {
		arg = arg[2:]
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "_") {
			arg = arg[1:]
		}
		negated = true
	}
	name, value, set = strings.Cut(arg, "=")
	return name, value, set, negated, true
}

// parseEngineFlags is V8's parse of node's arguments for it: the values of the flags it knows, by
// name, the messages it prints (each a line of stderr), and the arguments it leaves, which node
// reports as bad options.
func parseEngineFlags(args []string) (values map[string]any, messages, left []string) {
	types := engineFlagTypes()
	values = map[string]any{}
	failed := -1
	i := 0
	for i < len(args) {
		j := i
		arg := args[i]
		i++
		if arg == "--" {
			left = append(left, args[j:]...)
			i = len(args)
			break
		}
		name, value, set, negated, ok := splitEngineArg(arg)
		if !ok {
			left = append(left, arg)
			continue
		}
		name = engineFlagName(name)
		typ, known := types[name]
		if !known {
			left = append(left, arg)
			continue
		}
		boolType := typ == "bool" || typ == "maybe_bool"
		if !boolType && !set {
			if i >= len(args) {
				messages = append(messages, "Error: missing value for flag "+arg+" of type "+typ)
				failed = j
				left = append(left, arg)
				break
			}
			value, set = args[i], true
			i++
		}
		rest := ""
		switch typ {
		case "bool", "maybe_bool":
			values[name] = !negated
		case "int":
			n, r := cStrtol(value)
			values[name], rest = float64(int32(n)), r
		case "uint", "uint64", "size_t":
			// TryParseUnsigned: strtoll, so no value past int64's range, then the type's bound.
			limit := uint64(math.MaxUint64)
			if typ == "uint" {
				limit = math.MaxUint32
			}
			n, r, inRange := cStrtoll(value)
			if n < 0 || uint64(n) > limit || !inRange {
				messages = append(messages, "Error: Value for flag "+arg+" of type "+typ+" is out of bounds [0-"+
					strconv.FormatUint(limit, 10)+"]")
				failed = j
			} else {
				values[name] = float64(n)
			}
			rest = r
		case "float":
			f, r := cStrtod(value)
			values[name], rest = f, r
		case "string":
			values[name] = value
		}
		if boolType && set || !boolType && negated || rest != "" {
			messages = append(messages, "Error: illegal value for flag "+arg+" of type "+typ)
			if boolType {
				messages = append(messages, "To set or unset a boolean flag, use --flag or --no-flag.")
			}
			failed = j
			left = append(left, args[j:]...)
			i = len(args)
			break
		}
	}
	if failed >= 0 {
		messages = append(messages, "Try --help for options")
	}
	return values, messages, left
}

// cStrtol is C's strtol(s, &end, 10): the value and what is left after it (all of s when it has no
// number). A long is 32 bits on Windows, 64 elsewhere.
func cStrtol(s string) (int64, string) {
	n, rest, _ := cStrtoll(s)
	if runtime.GOOS == "windows" {
		n = max(min(n, math.MaxInt32), math.MinInt32)
	}
	return n, rest
}

// cStrtoll is C's strtoll(s, &end, 10): leading white space, a sign and digits; inRange is false
// where errno would be ERANGE, the value then clamped.
func cStrtoll(s string) (n int64, rest string, inRange bool) {
	t := strings.TrimLeft(s, " \t\n\v\f\r")
	k := 0
	if k < len(t) && (t[k] == '+' || t[k] == '-') {
		k++
	}
	d := k
	for d < len(t) && t[d] >= '0' && t[d] <= '9' {
		d++
	}
	if d == k {
		return 0, s, true
	}
	n, err := strconv.ParseInt(t[:d], 10, 64)
	if err != nil {
		if t[0] == '-' {
			return math.MinInt64, t[d:], false
		}
		return math.MaxInt64, t[d:], false
	}
	return n, t[d:], true
}

// cStrtod is C's strtod: the longest prefix of s that is a decimal or hexadecimal floating-point
// number, an infinity or a NaN, and what is left after it.
func cStrtod(s string) (float64, string) {
	t := strings.TrimLeft(s, " \t\n\v\f\r")
	k := 0
	if k < len(t) && (t[k] == '+' || t[k] == '-') {
		k++
	}
	lower := strings.ToLower(t[k:])
	for _, word := range []string{"infinity", "inf", "nan"} {
		if strings.HasPrefix(lower, word) {
			f, _ := strconv.ParseFloat(t[:k+len(word)], 64)
			return f, t[k+len(word):]
		}
	}
	hex := strings.HasPrefix(lower, "0x")
	digit := func(c byte) bool {
		return c >= '0' && c <= '9' || hex && (c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F')
	}
	end := k
	if hex {
		end += 2
	}
	mant := end
	for end < len(t) && digit(t[end]) {
		end++
	}
	if end < len(t) && t[end] == '.' {
		end++
		for end < len(t) && digit(t[end]) {
			end++
		}
	}
	if end == mant || end == mant+1 && t[mant] == '.' {
		if hex {
			return 0, t[k+1:]
		}
		return 0, s
	}
	exp := byte('e')
	if hex {
		exp = 'p'
	}
	if end < len(t) && (t[end]|0x20) == exp {
		e := end + 1
		if e < len(t) && (t[e] == '+' || t[e] == '-') {
			e++
		}
		if e < len(t) && t[e] >= '0' && t[e] <= '9' {
			for e < len(t) && t[e] >= '0' && t[e] <= '9' {
				e++
			}
			end = e
		}
	}
	num := t[:end]
	if hex && !strings.ContainsAny(num, "pP") {
		num += "p0"
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil && !strings.Contains(err.Error(), "range") {
		return 0, s
	}
	return f, t[end:]
}
