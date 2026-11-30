package v8

import (
	_ "embed"
	"strconv"
	"strings"
)

//go:embed v8flags.txt
var v8flagsText string

// v8flags are the flags V8 accepts, by name, with their type (v8flags.gen.js).
var v8flags = func() map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(v8flagsText), "\n") {
		if name, typ, ok := strings.Cut(line, " "); ok {
			m[name] = typ
		}
	}
	return m
}()

// parseV8Flags is V8's SetFlagsFromString over this engine: flags V8 knows are accepted (none of
// them tunes this engine), and the first one V8 would refuse stops the parse with V8's message,
// which is returned for stderr.
func parseV8Flags(s string) string {
	args := strings.Fields(s)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if name == "" {
			break
		}
		value, hasValue := "", false
		if k, v, ok := strings.Cut(name, "="); ok {
			name, value, hasValue = k, v, true
		}
		name = strings.ReplaceAll(name, "_", "-")
		negated := false
		typ, ok := v8flags[name]
		if !ok && strings.HasPrefix(name, "no") {
			name = strings.TrimPrefix(strings.TrimPrefix(name, "no"), "-")
			typ, ok = v8flags[name]
			negated = ok
		}
		var msg string
		switch {
		case !ok:
			msg = "Error: unrecognized flag " + arg + "\n"
		case typ == "bool" || typ == "maybe_bool":
			if hasValue {
				msg = "Error: illegal value for flag " + arg + " of type " + typ + "\n" +
					"To set or unset a boolean flag, use --flag or --no-flag.\n"
			}
		default:
			if !hasValue && !negated && i+1 < len(args) {
				i++
				value, hasValue = args[i], true
			}
			if !hasValue {
				msg = "Error: missing value for flag " + arg + " of type " + typ + "\n"
			} else if !validFlagValue(typ, value) {
				msg = "Error: illegal value for flag " + arg + " of type " + typ + "\n"
			}
		}
		if msg != "" {
			if rest := args[i+1:]; len(rest) > 0 {
				msg += "The remaining arguments were ignored: " + strings.Join(rest, " ") + "\n"
			}
			return msg + "Try --help for options\n"
		}
	}
	return ""
}

func validFlagValue(typ, v string) bool {
	var err error
	switch typ {
	case "int":
		_, err = strconv.ParseInt(v, 10, 64)
	case "uint", "uint64", "size_t":
		_, err = strconv.ParseUint(v, 10, 64)
	case "float":
		_, err = strconv.ParseFloat(v, 64)
	}
	return err == nil
}
