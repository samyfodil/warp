package builtin

import (
	"encoding/json"
	"maps"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/libsrc"
)

// V8's flags as node hands them on (V8 FlagList::SetFlagsFromCommandLine with remove_flags): the
// flags of the V8 node 23.11.1 embeds (v8flags_<arch>.json, which v8flags.gen.js writes on Linux),
// parsed as V8 parses them, with its messages, and V8's help of them. The values warp's engine
// takes are EngineFlag's.

// linuxOnlyEngineFlags are the V8 flags it defines under V8_OS_LINUX (Android's too), whatever the
// architecture (flag-definitions.h).
var linuxOnlyEngineFlags = map[string]bool{"multi-mapped-mock-allocator": true}

// arm64OnlyEngineFlags are the flags V8 defines for V8_TARGET_ARCH_ARM64 alone.
var arm64OnlyEngineFlags = map[string]bool{"sim-abort-on-bad-auth": true}

// windowsEngineValues are the values V8's help prints of the flags V8 starts otherwise on Windows
// than on Linux: ENABLE_LOG_COLOUR is false there (flag-definitions.h).
var windowsEngineValues = map[string]string{"log-colour": "--no-log-colour"}

// engineFlag is a V8 flag as V8's help lists it: its name, type ("bool", "maybe_bool", "int",
// "uint", "uint64", "float", "size_t", "string") and comment, and its value as the help prints it
// when node starts (start) and once V8::Initialize has enforced V8's implications (init).
type engineFlag struct{ name, typ, comment, start, init string }

// engineFlagList is this system's V8 flags in V8's order.
var engineFlagList = sync.OnceValue(func() []engineFlag {
	var table struct {
		Flags [][]string `json:"flags"`
	}
	if err := json.Unmarshal(v8FlagsJSON, &table); err != nil {
		return nil
	}
	linux := runtime.GOOS == "linux" || runtime.GOOS == "android"
	list := make([]engineFlag, 0, len(table.Flags))
	for _, f := range table.Flags {
		if len(f) < 4 || linuxOnlyEngineFlags[f[0]] && !linux || arm64OnlyEngineFlags[f[0]] && runtime.GOARCH != "arm64" {
			continue
		}
		e := engineFlag{name: f[0], typ: f[1], comment: f[2], start: f[3], init: f[3]}
		if len(f) > 4 {
			e.init = f[4]
		}
		if v, ok := windowsEngineValues[e.name]; ok && runtime.GOOS == "windows" {
			e.start, e.init = v, v
		}
		list = append(list, e)
	}
	return list
})

var engineFlagIndex = sync.OnceValue(func() map[string]int {
	m := map[string]int{}
	for i, f := range engineFlagList() {
		m[f.name] = i
	}
	return m
})

// engineFlagNamed is the V8 flag named name.
func engineFlagNamed(name string) (engineFlag, bool) {
	i, ok := engineFlagIndex()[name]
	if !ok {
		return engineFlag{}, false
	}
	return engineFlagList()[i], true
}

// engineFlagTypes are the V8 flags by name and type.
var engineFlagTypes = sync.OnceValue(func() map[string]string {
	types := map[string]string{}
	for _, f := range engineFlagList() {
		types[f.name] = f.typ
	}
	maps.Copy(types, archEngineFlags)
	return types
})

// EngineFlagDefault is the value V8 starts the flag name with, typed as EngineFlag's; nil for a
// flag V8 does not have.
func EngineFlagDefault(name string) any {
	for _, f := range engineFlagList() {
		if f.name == name {
			return f.parse(f.start)
		}
	}
	return nil
}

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

// parseEngineFlags is V8's SetFlagsFromCommandLine: the values of the flags it knows, by name, the
// messages it prints (each a line of stderr), and, with remove (node's parse of its arguments for
// V8), the arguments it leaves, which node reports as bad options. Without it (SetFlagsFromString)
// a flag V8 does not know ends the parse as a refused value does.
func parseEngineFlags(args []string, remove bool) (values map[string]any, messages, left []string) {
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
		if !known && remove {
			left = append(left, arg)
			continue
		}
		if !known {
			messages = append(messages, "Error: unrecognized flag "+arg)
			failed = j
			break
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
			values[name], rest = int64(int32(n)), r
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
				values[name] = uint64(n)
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
		if !remove && failed+1 < len(args) {
			messages = append(messages, "The remaining arguments were ignored: "+strings.Join(args[failed+1:], " "))
		}
		messages = append(messages, "Try --help for options")
	}
	return values, messages, left
}

// engineFlags are the values V8 took of its flags, by name: the process's, which its threads share
// and setFlagsFromString changes while they run. given are the ones node's command line gave, as
// V8 holds them before it enforces their implications, and started the values V8 started with.
// gcName is the gc extension's function name, fixed as V8 registers the extension, at the start
// (GCFunctionName): --expose-gc-as's, "gc" when it is empty or not given.
type engineFlags struct {
	mu       sync.Mutex
	values   map[string]any
	given    map[string]any
	started  map[string]any
	gcName   string
	warnings []string // what V8::Initialize prints of the implications
}

func newEngineFlags() *engineFlags {
	return &engineFlags{values: map[string]any{}, given: map[string]any{}, gcName: "gc"}
}

func (f *engineFlags) get(name string) any {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[name]
}

func (f *engineFlags) set(values map[string]any) {
	f.mu.Lock()
	maps.Copy(f.values, values)
	f.mu.Unlock()
}

// start sets the flags the process starts with, and then their implications, as V8::Initialize
// enforces them (enforceImplications; SetFlagsFromString enforces none later).
func (f *engineFlags) start(values map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.Copy(f.given, values)
	maps.Copy(f.values, values)
	f.warnings = enforceImplications(f.values, f.given)
	if as, _ := f.values["expose-gc-as"].(string); as != "" {
		f.gcName = as
	}
	f.started = maps.Clone(f.values)
}

// help is V8's help as it prints it now: once V8 is initialized (init), its flags' values now and
// the CPU features it probed with those it started with; else those node's command line gave.
func (f *engineFlags) help(init bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !init {
		return engineHelp(engineView{f.given, false}, engineView{f.given, false})
	}
	return engineHelp(engineView{f.values, true}, engineView{f.started, true})
}

func (f *engineFlags) name() string {
	if f == nil {
		return "gc"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gcName
}

// EngineInitMessages are the lines V8::Initialize prints to stderr as it enforces the implications of
// the flags the process starts with, as a flag --jitless disables.
func (o *Options) EngineInitMessages() []string {
	if o.engine == nil {
		return nil
	}
	o.engine.mu.Lock()
	defer o.engine.mu.Unlock()
	return o.engine.warnings
}

// SetEngineFlags is V8's SetFlagsFromString: s's flags, split at white space, set for the process,
// a flag V8 does not know or a value it refuses ending the parse. Those that apply to a realm
// (EngineOptions) do to the ones made from now on (ApplyEngineFlags). It returns the lines V8
// prints to stderr, and, when s sets --help, the help V8 then prints to stdout before it exits the
// process with 0.
func (o *Options) SetEngineFlags(s string) (messages []string, help string) {
	values, messages, _ := parseEngineFlags(strings.FieldsFunc(s, isCSpace), false)
	if o.engine == nil {
		o.engine = newEngineFlags()
	}
	o.engine.set(values)
	if values["help"] == true {
		help = o.engine.help(true)
	}
	return messages, help
}

// EngineHelp is the help V8 prints of its flags when node's command line asks for it
// (--v8-options): their values as the command line gave them.
func (o *Options) EngineHelp() string {
	if o.engine == nil {
		o.engine = newEngineFlags()
	}
	return o.engine.help(false)
}

// isCSpace is C's isspace in the C locale.
func isCSpace(c rune) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// EngineFeaturesOff are the language features node v23.11.1's V8 (12.9) does not ship, which a
// Runtime that runs as node is made without, its own pow among them.
const EngineFeaturesOff = js.FeatureTemporal | js.FeatureShadowRealm | js.FeatureExplicitResourceManagement |
	js.FeatureFloat16Array | js.FeatureErrorIsError | js.FeatureAtomicsPause | js.FeatureIteratorSequencing |
	js.FeatureJointIteration | js.FeatureMathSumPrecise | js.FeaturePromiseAllKeyed | js.FeatureRegExpEscape |
	js.FeatureUint8ArrayBase64 | js.FeatureImmutableArrayBuffer | js.FeatureUpsert | js.FeatureIntlLocaleInfoFunctions |
	js.FeatureIntlLocaleVariants | js.FeatureErrorStackAccessor | js.FeatureStdMathPow | js.FeatureSourcePhaseImports |
	js.FeatureImportDefer | js.FeatureFunctionNames

// EngineOptions are the options js.New takes for a Runtime of o's process: the language of node's
// V8 with the features o's V8 flags turn on, the bytecode tier alone under --jitless, Linux perf's
// map of the code under --perf-basic-prof (V8 makes it only on Linux),
// Error.stackTraceLimit (--stack-trace-limit) and the
// gc extension (--expose-gc, --expose-gc-as), which the main realm gets once node.Enable has made
// the globals node's snapshot holds; and the source of node's lib scripts, whose functions warp
// writes in Go. A nil o gives no flags.
func EngineOptions(o *Options) []js.Option {
	opts := []js.Option{js.WithoutFeatures(featuresOff(o)), js.WithDeferredExtensions(), js.WithScriptSource(libsrc.Source)}
	if o.EngineFlag("jitless") == true {
		opts = append(opts, js.WithInterpreterOnly()) // no executable memory: the bytecode tier only
	}
	if o.EngineFlag("perf-basic-prof") == true && runtime.GOOS == "linux" {
		dir, ok := o.EngineFlag("perf-basic-prof-path").(string)
		if !ok {
			dir = "/tmp"
		}
		opts = append(opts, js.WithPerfBasicProf(dir))
	}
	if n, ok := o.EngineFlag("stack-trace-limit").(int64); ok {
		opts = append(opts, js.WithStackTraceLimit(int(n)))
	}
	if name := exposeGC(o); name != "" {
		opts = append(opts, js.WithExposeGC(name))
	}
	return opts
}

// featuresOff are the features of EngineFeaturesOff o's V8 flags do not turn on, and those they
// turn off.
func featuresOff(o *Options) js.Feature {
	off := EngineFeaturesOff
	for _, f := range engineFeatures {
		switch o.EngineFlag(f.flag) {
		case true:
			off &^= f.feature
		case false:
			off |= f.feature
		}
	}
	return off
}

// ApplyEngineFlags has the realms r makes and the code it parses from now on take o's V8 flags as
// EngineOptions does, as V8 reads them as it makes a context and as it parses: after
// SetEngineFlags.
func ApplyEngineFlags(r *js.Runtime, o *Options) {
	r.SetWithoutFeatures(featuresOff(o))
	if n, ok := o.EngineFlag("stack-trace-limit").(int64); ok {
		r.SetStackTraceLimit(int(n))
	}
	r.SetExposeGC(exposeGC(o))
}

// exposeGC is the gc extension's global name (engineFlags.gcName) with --expose-gc, "" without.
func exposeGC(o *Options) string {
	if o.EngineFlag("expose-gc") != true {
		return ""
	}
	return o.engine.name()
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
