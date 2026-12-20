package builtin

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// PrintHelp is node's internal/main/print_help: `node --help`. It prepares the main thread's
// execution and logs the usage, each option with its help text, and the environment variables
// node reads, in columns three quarters as wide as process.stdout's terminal (70 at least).
func PrintHelp(r *js.Runtime) error {
	m := &mainModule{r: r, l: goutil.NewLib(r), main: goutil.NewFrames(r, "node:internal/main/print_help")}
	var err error
	if m.preExec, err = Require(r, "internal/process/pre_execution"); err != nil {
		return err
	}
	return m.main.In("", 234, 1, func() error {
		if err := m.call(m.preExec, "prepareMainThreadExecution"); err != nil {
			return err
		}
		m.main.At("", 236, 1)
		if err := m.call(m.preExec, "markBootstrapComplete"); err != nil {
			return err
		}
		m.main.At("", 238, 15)
		proc, err := r.Get("process")
		if err != nil {
			return err
		}
		stdout, err := m.l.Get(proc, "stdout")
		if err != nil {
			return err
		}
		m.main.At("", 238, 1)
		return m.main.In("print", 204, 37, func() error { return m.printHelp(proc, stdout) })
	})
}

// helpEntry is an option, or an environment variable, as print_help's format reads it.
type helpEntry struct {
	name string
	info optionInfo
}

// helpFormat is format's argument: the entries, the aliases (from, to) in their map's order, and
// the columns' widths.
type helpFormat struct {
	options       []helpEntry
	info          map[string]optionInfo
	aliases       [][2]any
	first, second int
}

// printHelp is print_help's print(stream).
func (m *mainModule) printHelp(proc, stream js.Value) error {
	r := m.r
	table, err := optionTable()
	if err != nil {
		return err
	}
	cols, err := m.l.Get(stream, "columns")
	if err != nil {
		return err
	}
	var c float64
	if cols.ToBoolean() {
		if c, err = cols.ToNumber(); err != nil {
			return err
		}
	}
	width := math.Max(70, c*0.75)
	f := helpFormat{info: map[string]optionInfo{}, aliases: table.Aliases,
		first: int(math.Floor(width * 0.4)), second: int(math.Floor(width * 0.57))}
	for _, o := range table.Options {
		f.options = append(f.options, helpEntry(o))
		f.info[o.name] = o.info
	}
	for _, o := range []helpEntry{{"-", optionInfo{HelpText: "script read from stdin (default if no file name is provided, interactive mode if a tty)"}},
		{"--", optionInfo{HelpText: "indicate the end of node options"}}} {
		f.options = append(f.options, o)
		f.info[o.name] = o.info
	}
	m.main.At("print", 220, 18)
	options, err := m.formatHelp(f)
	if err != nil {
		return err
	}
	env, err := m.helpEnvVars(proc)
	if err != nil {
		return err
	}
	m.main.At("print", 226, 17)
	envText, err := m.formatHelp(helpFormat{options: env, first: f.first, second: f.second})
	if err != nil {
		return err
	}
	text := "Usage: node [options] [ script.js ] [arguments]\n" +
		"       node inspect [options] [ script.js | host:port ] [arguments]\n\n" +
		"Options:\n" + indentHelp(options, 2) + "\nEnvironment variables:\n" + envText +
		"\nDocumentation can be found at https://nodejs.org/"
	m.main.At("print", 231, 11)
	console, err := Require(r, "internal/console/global")
	if err != nil {
		return err
	}
	_, err = m.l.Invoke(console, "log", "console.log", m.l.Text(text))
	return err
}

// helpEnvVars are print_help's envVars, the environment variables node reads with their help
// text, NODE_PATH's with the platform's path delimiter, as the build's config has them. Its
// NODE_ICU_DATA text is empty: node's string + hasSmallICU ? "" : string adds before it tests.
func (m *mainModule) helpEnvVars(proc js.Value) ([]helpEntry, error) {
	config, err := Binding(m.r, "config")
	if err != nil {
		return nil, err
	}
	hasIntl, err := m.l.Get(config, "hasIntl")
	if err != nil {
		return nil, err
	}
	hasNodeOptions, err := m.l.Get(config, "hasNodeOptions")
	if err != nil {
		return nil, err
	}
	path, err := Require(m.r, "path")
	if err != nil {
		return nil, err
	}
	delimiter, err := m.l.Get(path, "delimiter")
	if err != nil {
		return nil, err
	}
	versions, err := m.l.Get(proc, "versions")
	if err != nil {
		return nil, err
	}
	openssl, err := m.l.Get(versions, "openssl")
	if err != nil {
		return nil, err
	}
	env := []helpEntry{
		{"FORCE_COLOR", optionInfo{HelpText: "when set to 'true', 1, 2, 3, or an empty string causes NO_COLOR and NODE_DISABLE_COLORS to be ignored."}},
		{"NO_COLOR", optionInfo{HelpText: "Alias for NODE_DISABLE_COLORS"}},
		{"NODE_DEBUG", optionInfo{HelpText: "','-separated list of core modules that should print debug information"}},
		{"NODE_DEBUG_NATIVE", optionInfo{HelpText: "','-separated list of C++ core debug categories that should print debug output"}},
		{"NODE_DISABLE_COLORS", optionInfo{HelpText: "set to 1 to disable colors in the REPL"}},
		{"NODE_EXTRA_CA_CERTS", optionInfo{HelpText: "path to additional CA certificates file. Only read once during process startup."}},
		{"NODE_NO_WARNINGS", optionInfo{HelpText: "set to 1 to silence process warnings"}},
		{"NODE_PATH", optionInfo{HelpText: "'" + delimiter.String() + "'-separated list of directories prefixed to the module search path"}},
		{"NODE_PENDING_DEPRECATION", optionInfo{HelpText: "set to 1 to emit pending deprecation warnings"}},
		{"NODE_PENDING_PIPE_INSTANCES", optionInfo{HelpText: "set the number of pending pipe instance handles on Windows"}},
		{"NODE_PRESERVE_SYMLINKS", optionInfo{HelpText: "set to 1 to preserve symbolic links when resolving and caching modules"}},
		{"NODE_REDIRECT_WARNINGS", optionInfo{HelpText: "write warnings to path instead of stderr"}},
		{"NODE_REPL_HISTORY", optionInfo{HelpText: "path to the persistent REPL history file"}},
		{"NODE_REPL_EXTERNAL_MODULE", optionInfo{HelpText: "path to a Node.js module which will be loaded in place of the built-in REPL"}},
		{"NODE_SKIP_PLATFORM_CHECK", optionInfo{HelpText: "set to 1 to skip the check for a supported platform during Node.js startup"}},
		{"NODE_TLS_REJECT_UNAUTHORIZED", optionInfo{HelpText: "set to 0 to disable TLS certificate validation"}},
		{"NODE_V8_COVERAGE", optionInfo{HelpText: "directory to output v8 coverage JSON to"}},
		{"TZ", optionInfo{HelpText: "specify the timezone configuration"}},
		{"UV_THREADPOOL_SIZE", optionInfo{HelpText: "sets the number of threads used in libuv's threadpool"}},
	}
	if hasIntl.ToBoolean() {
		env = append(env, helpEntry{"NODE_ICU_DATA", optionInfo{}})
	}
	if hasNodeOptions.ToBoolean() {
		env = append(env, helpEntry{"NODE_OPTIONS", optionInfo{HelpText: "set CLI options in the environment via a space-separated list"}})
	}
	if openssl.ToBoolean() {
		env = append(env,
			helpEntry{"OPENSSL_CONF", optionInfo{HelpText: "load OpenSSL configuration from file"}},
			helpEntry{"SSL_CERT_DIR", optionInfo{HelpText: "sets OpenSSL's directory of trusted certificates when used in conjunction with --use-openssl-ca"}},
			helpEntry{"SSL_CERT_FILE", optionInfo{HelpText: "sets OpenSSL's trusted certificate file when used in conjunction with --use-openssl-ca"}})
	}
	return env, nil
}

// formatHelp is print_help's format: the entries with help text sorted by locale (a default-true
// option as its --no- form), each name with its aliases and argument in the first column and the
// help text folded into the second, the first column narrowed when more than four of its spaces
// go unused.
func (m *mainModule) formatHelp(f helpFormat) (string, error) {
	prim, err := Primordials(m.r)
	if err != nil {
		return "", err
	}
	localeCompare, err := m.l.Get(prim, "StringPrototypeLocaleCompare")
	if err != nil {
		return "", err
	}
	sortName := func(e helpEntry) string {
		if e.info.DefaultIsTrue {
			return "--no-" + e.name[2:]
		}
		return e.name
	}
	sorted := slices.Clone(f.options)
	slices.SortStableFunc(sorted, func(a, b helpEntry) int {
		if err != nil {
			return 0
		}
		var c js.Value
		if c, err = m.l.Call(localeCompare, js.Value{}, "StringPrototypeLocaleCompare", m.l.Text(sortName(a)), m.l.Text(sortName(b))); err != nil {
			return 0
		}
		var n float64
		n, err = c.ToNumber()
		return cmp.Compare(n, 0)
	})
	if err != nil {
		return "", err
	}
	var text strings.Builder
	maxFirst := 0
	for _, e := range sorted {
		if e.info.HelpText == "" {
			continue
		}
		display := sortName(e)
		arg, err := m.argDescription(e.info.Type)
		if err != nil {
			return "", err
		}
		if arg != "" {
			display += "=" + arg
		}
		for _, a := range f.aliases {
			from, _ := a[0].(string)
			to, _ := a[1].([]any)
			var target string
			if len(to) > 0 {
				target, _ = to[0].(string)
			}
			if target == e.name && len(to) == 1 {
				display = from + ", " + display
			}
			targetArg := "..."
			if info, ok := f.info[target]; ok {
				if targetArg, err = m.argDescription(info.Type); err != nil {
					return "", err
				}
			}
			switch from {
			case e.name + "=":
				display += "[=" + targetArg + "]"
			case e.name + " <arg>":
				display += " [" + targetArg + "]"
			}
		}
		help := e.info.HelpText
		if v, ok := OptionValue(m.r, e.name).(bool); ok && v == !e.info.DefaultIsTrue {
			help += " (currently set)"
		}
		text.WriteString(display)
		n := utf16Len(display)
		maxFirst = max(maxFirst, n)
		if n >= f.first {
			text.WriteString("\n" + strings.Repeat(" ", f.first))
		} else {
			text.WriteString(strings.Repeat(" ", f.first-n))
		}
		text.WriteString(strings.TrimLeftFunc(indentHelp(foldHelp(help, f.second), f.first), value.IsJSWhiteSpace) + "\n")
	}
	if maxFirst < f.first-4 {
		f.first = maxFirst + 2
		return m.formatHelp(f)
	}
	return text.String(), nil
}

// argDescription is print_help's getArgDescription: what an option of type takes, after its "=".
func (m *mainModule) argDescription(typ int) (string, error) {
	switch typ {
	case optNoOp, optV8Option, optBoolean:
		return "", nil
	case optHostPort:
		return "[host:]port", nil
	case optInteger, optUInteger, optString, optStringList:
		return "...", nil
	}
	assert, err := Require(m.r, "assert")
	if err != nil {
		return "", err
	}
	_, err = m.l.Invoke(assert, "fail", "require(...).fail", m.l.Text(fmt.Sprintf("unknown option type %d", typ)))
	return "", err
}

// The option types of internalBinding('options').types (src/node_options.h's OptionType).
const (
	optNoOp = iota
	optV8Option
	optBoolean
	optInteger
	optUInteger
	optString
	optHostPort
	optStringList
)

// indentHelp is print_help's indent, /^/gm replaced by depth spaces: at the start of text and
// after each line terminator, the last one included.
func indentHelp(text string, depth int) string {
	pad := strings.Repeat(" ", depth)
	var b strings.Builder
	b.WriteString(pad)
	for _, c := range text {
		b.WriteRune(c)
		if c == '\n' || c == '\r' || c == ' ' || c == ' ' {
			b.WriteString(pad)
		}
	}
	return b.String()
}

// foldHelp is print_help's fold, /([^\n]{0,width})( |$)/g replaced: each run of at most width
// characters of a line that a space or the text's end follows, the space made a newline. What no
// match covers, a word longer than width, is left as it is.
func foldHelp(text string, width int) string {
	u := utf16.Encode([]rune(text))
	out := make([]uint16, 0, len(u)+len(u)/width+1)
	for i := 0; i < len(u); {
		end := i
		for end < len(u) && end-i < width && u[end] != '\n' {
			end++
		}
		k := end
		for ; k >= i; k-- {
			if k == len(u) || u[k] == ' ' {
				break
			}
		}
		if k < i {
			out = append(out, u[i])
			i++
			continue
		}
		out = append(out, u[i:k]...)
		if k == len(u) {
			i = k
			continue
		}
		out = append(out, '\n')
		i = k + 1
	}
	return string(utf16.Decode(out))
}

// utf16Len is s's length as JavaScript counts it, in UTF-16 code units.
func utf16Len(s string) int {
	n := 0
	for _, c := range s {
		n += utf16.RuneLen(c)
	}
	return n
}
