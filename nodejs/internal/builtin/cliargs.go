package builtin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/dotenv"
)

// Option types and environment settings (src/node_options.h).
const (
	kNoOp = iota
	kV8Option
	kBoolean
	kInteger
	kUInteger
	kString
	kHostPort
	kStringList
)

const (
	kAllowedInEnvvar = iota
	kDisallowedInEnvvar
)

// defaultInspectorPort is DebugOptions::kDefaultInspectorPort.
const defaultInspectorPort = 9229

// HostPort is the value of an option of a host and a port (--inspect-port).
type HostPort struct {
	Host string
	Port int
}

// implications are node's Implies and ImpliesNot (src/node_options.cc): an option given sets
// another, a boolean of node's or one of V8's, which V8 is then given. A negated option implies by
// its --no- name.
var implications = []struct {
	from, to string
	value    bool
}{
	{"--inspect-brk", "--inspect", true},
	{"--inspect-brk-node", "--inspect", true},
	{"--inspect-wait", "--inspect", true},
	{"--env-file", "[has_env_file_string]", true},
	{"--env-file-if-exists", "[has_env_file_string]", true},
	{"--trace-env-js-stack", "--trace-env", true},
	{"--trace-env-native-stack", "--trace-env", true},
	{"--watch-path", "--watch", true},
	{"--eval", "[has_eval_string]", true},
	{"--experimental-transform-types", "--experimental-strip-types", true},
	{"--experimental-transform-types", "--enable-source-maps", true},
	{"--report-signal", "--report-on-signal", true},
	{"--experimental-shadow-realm", "--harmony-shadow-realm", true},
	{"--harmony-shadow-realm", "--experimental-shadow-realm", true},
	{"--no-harmony-shadow-realm", "--experimental-shadow-realm", false},
	{"--build-snapshot-config", "--build-snapshot", true},
	{"--use-openssl-ca", "[ssl_openssl_cert_store]", true},
	{"--use-bundled-ca", "[ssl_openssl_cert_store]", false},
	{"--node-memory-debug", "--debug-arraybuffer-allocations", true},
	{"--node-memory-debug", "--verify-base-objects", true},
}

// Options are one Runtime's node options, what getOptionValue answers: the table's defaults as a
// command line, NODE_OPTIONS or a Worker's execArgv set them.
type Options struct {
	values map[string]any
	// ExecArgv is process.execArgv: the command line's options as they were given.
	ExecArgv []string
	// EngineArgs are the options node hands V8: V8's own, and the ones node does not know.
	EngineArgs []string
	// engine is V8's flags, the process's.
	engine *engineFlags
	// process is what packages keep for the process (ProcessData).
	process *processData
}

// processData is ProcessData's values, which a process's threads share.
type processData struct {
	mu     sync.Mutex
	values map[any]any
}

// ProcessData is what r's process keeps under key, which a Worker's runtime and its parent's
// share, as the threads of a process do OpenSSL's state: init's value, made the first time any of
// them asks.
func ProcessData(r *js.Runtime, key any, init func() any) any {
	p := RuntimeOptions(r).process
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.values[key]
	if !ok {
		v = init()
		p.values[key] = v
	}
	return v
}

func newProcessData() *processData { return &processData{values: map[any]any{}} }

// NewOptions are the options of a command line that gives none.
func NewOptions() (*Options, error) {
	table, err := optionTable()
	if err != nil {
		return nil, err
	}
	return &Options{values: maps.Clone(table.Values.m), engine: newEngineFlags(), process: newProcessData()}, nil
}

// Clone is a copy of o: a Worker's options start as its parent's. V8's flags and ProcessData it
// shares, as the threads of a process do.
func (o *Options) Clone() *Options {
	c := &Options{values: maps.Clone(o.values), ExecArgv: slices.Clone(o.ExecArgv), EngineArgs: slices.Clone(o.EngineArgs),
		engine: o.engine, process: o.process}
	for k, v := range c.values {
		if list, ok := v.([]string); ok {
			c.values[k] = slices.Clone(list)
		}
	}
	return c
}

// Value is the option's value: a bool, float64, string, []string or HostPort, nil for an option
// node does not have or one it hands V8.
func (o *Options) Value(name string) any { return o.values[name] }

// setBool sets a boolean option and its --no- entry (GetCLIOptionsValues lists both).
func (o *Options) setBool(name string, v bool) {
	o.values[name] = v
	o.values["--no"+name[1:]] = !v
}

// argsInfo is node's ArgsInfo: the arguments left, after the ones an alias expanded into.
type argsInfo struct {
	underlying, synthetic []string
	exec                  *[]string
}

func (a *argsInfo) empty() bool { return len(a.underlying)+len(a.synthetic) == 0 }

func (a *argsInfo) first() string {
	if len(a.synthetic) > 0 {
		return a.synthetic[0]
	}
	return a.underlying[0]
}

// popFirst takes the next argument; one the command line gave, but `--`, joins exec.
func (a *argsInfo) popFirst() string {
	if len(a.synthetic) > 0 {
		s := a.synthetic[0]
		a.synthetic = a.synthetic[1:]
		return s
	}
	s := a.underlying[0]
	a.underlying = a.underlying[1:]
	if a.exec != nil && s != "--" {
		*a.exec = append(*a.exec, s)
	}
	return s
}

// Parse is node's OptionsParser::Parse over args (the program name left out): the options up to
// the first argument that is none, `-` or `--`, set in o, then CheckOptions. It returns the
// arguments the options left, and node's errors. env is a parse of NODE_OPTIONS, where only the
// options node allows there may be, and nothing goes to execArgv.
func (o *Options) Parse(args []string, env bool) (rest, errs []string) {
	return o.parse(args, env, false)
}

// parse is Parse by the parser of a process's options, or, isolate, by the per-isolate one, which a
// Worker's options take: it knows none of the per-process options.
func (o *Options) parse(args []string, env, isolate bool) (rest, errs []string) {
	table, err := optionTable()
	if err != nil {
		return args, []string{err.Error()}
	}
	alias := func(name string) ([]string, bool) {
		if isolate && perProcessOptions[name] {
			return nil, false
		}
		exp, ok := table.aliases[name]
		return exp, ok
	}
	a := &argsInfo{underlying: slices.Clone(args)}
	if !env {
		a.exec = &o.ExecArgv
	}
	for !a.empty() && len(errs) == 0 {
		if f := a.first(); len(f) <= 1 || f[0] != '-' {
			break
		}
		arg := a.popFirst()
		if arg == "--" {
			if env {
				errs = append(errs, "-- is not allowed in NODE_OPTIONS")
			}
			break
		}
		// Only a double-dash option takes --foo=bar (-e=a is no --eval=a).
		equals := -1
		if strings.HasPrefix(arg, "--") {
			equals = strings.IndexByte(arg, '=')
		}
		name := arg
		if equals >= 0 {
			name = arg[:equals]
		}
		originalName := name
		if equals >= 0 {
			originalName += "="
		}
		if len(name) > 2 {
			name = name[:2] + strings.ReplaceAll(name[2:], "_", "-")
		}
		negation := strings.HasPrefix(name, "--no-")
		if negation {
			name = "--" + name[len("--no-"):]
		}
		for {
			exp, ok := alias(name)
			if !ok && equals >= 0 {
				exp, ok = alias(name + "=")
			}
			if !ok && !a.empty() && a.first() != "" && a.first()[0] != '-' {
				exp, ok = alias(name + " <arg>")
			}
			if !ok {
				break
			}
			prev := name
			name = exp[0]
			if len(exp) > 1 {
				a.synthetic = append(slices.Clone(exp[1:]), a.synthetic...)
			}
			if name == prev {
				break
			}
		}
		info, known := table.info[name]
		known = known && !(isolate && perProcessOptions[name])
		if env && (!known || info.EnvVarSettings == kDisallowedInEnvvar) {
			errs = append(errs, originalName+" is not allowed in NODE_OPTIONS")
			break
		}
		implied := name
		if negation {
			implied = "--no-" + name[2:]
		}
		for _, imp := range implications {
			if imp.from != implied || isolate && perProcessOptions[imp.from] {
				continue
			}
			if table.info[imp.to].Type == kV8Option {
				o.EngineArgs = append(o.EngineArgs, imp.to)
			} else {
				o.setBool(imp.to, imp.value)
			}
		}
		if !known {
			o.EngineArgs = append(o.EngineArgs, arg)
			continue
		}
		// V8 validates its own negations.
		if negation && info.Type != kBoolean && info.Type != kV8Option {
			errs = append(errs, arg+" is an invalid negation because it is not a boolean option")
			break
		}
		var value string
		if info.Type != kBoolean && info.Type != kNoOp && info.Type != kV8Option {
			if equals >= 0 {
				if value = arg[equals+1:]; value == "" {
					errs = append(errs, originalName+" requires an argument")
					break
				}
			} else {
				if a.empty() {
					errs = append(errs, originalName+" requires an argument")
					break
				}
				value = a.popFirst()
				if value != "" && value[0] == '-' {
					errs = append(errs, originalName+" requires an argument")
					break
				}
				if strings.HasPrefix(value, `\-`) {
					value = value[1:]
				}
			}
		}
		switch info.Type {
		case kBoolean:
			o.setBool(name, !negation)
		case kInteger:
			if name == "--stack-trace-limit" {
				o.EngineArgs = append(o.EngineArgs, arg)
			}
			o.values[name] = float64(atoll(value))
		case kUInteger:
			o.values[name] = float64(strtoull(value))
		case kString:
			o.values[name] = value
		case kStringList:
			list, _ := o.values[name].([]string)
			o.values[name] = append(slices.Clone(list), value)
		case kHostPort:
			hp, perr := splitHostPort(value)
			if perr != "" {
				errs = append(errs, perr)
			}
			cur, _ := o.values[name].(HostPort)
			if hp.Host != "" {
				cur.Host = hp.Host
			}
			cur.Port = hp.Port
			o.values[name] = cur
		case kV8Option:
			o.EngineArgs = append(o.EngineArgs, arg)
		}
	}
	// What an alias expanded into and the parse left is dropped, as node's ArgsInfo drops it.
	return a.underlying, append(errs, o.check(a.underlying, isolate)...)
}

// atoll is C's atoll: leading white space, a sign, then the decimal digits up to the first other
// character.
func atoll(s string) int64 {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	var n int64
	for i := 0; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		n = n*10 + int64(s[i]-'0')
	}
	if neg {
		return -n
	}
	return n
}

// strtoull is C's strtoull(s, nullptr, 10): atoll's syntax, a negative value wrapping around, one
// past the range the largest.
func strtoull(s string) uint64 {
	s = strings.TrimLeft(s, " \t\n\v\f\r")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.ParseUint(s[:end], 10, 64)
	if err != nil && end > 0 {
		return ^uint64(0)
	}
	if neg {
		return -n
	}
	return n
}

// splitHostPort is node's SplitHostPort: a bracketed IPv6 host, a port, a host, or host:port, and
// the error of a port out of range.
func splitHostPort(arg string) (HostPort, string) {
	if host := removeBrackets(arg); len(host) < len(arg) {
		return HostPort{host, defaultInspectorPort}, ""
	}
	colon := strings.LastIndexByte(arg, ':')
	if colon < 0 {
		for _, c := range []byte(arg) {
			if c < '0' || c > '9' {
				return HostPort{arg, defaultInspectorPort}, ""
			}
		}
		port, err := parsePort(arg)
		return HostPort{"", port}, err
	}
	port, err := parsePort(arg[colon+1:])
	return HostPort{removeBrackets(arg[:colon]), port}, err
}

func removeBrackets(host string) string {
	if len(host) >= 2 && host[0] == '[' && host[len(host)-1] == ']' {
		return host[1 : len(host)-1]
	}
	return host
}

// parsePort is ParseAndValidatePort: std::from_chars of a uint16_t, the digits it reads.
func parsePort(s string) (int, string) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, err := strconv.ParseUint(s[:end], 10, 16)
	if err != nil && end > 0 {
		return 0, "must be 0 or in range 1024 to 65535."
	}
	if n != 0 && n < 1024 {
		return int(n), "must be 0 or in range 1024 to 65535."
	}
	return int(n), ""
}

// check is the options' CheckOptions (PerProcessOptions', unless isolate, then EnvironmentOptions'
// and DebugOptions'): the errors of values or combinations node refuses, rest the arguments the
// parse left.
func (o *Options) check(rest []string, isolate bool) []string {
	var errs []string
	str := func(name string) string { s, _ := o.values[name].(string); return s }
	on := func(name string) bool { b, _ := o.values[name].(bool); return b }
	num := func(name string) float64 { n, _ := o.values[name].(float64); return n }
	if !isolate {
		if on("--use-openssl-ca") && on("--use-bundled-ca") {
			errs = append(errs, "either --use-openssl-ca or --use-bundled-ca can be used, not both")
		}
		if heap := int64(num("--secure-heap")); heap >= 2 {
			if heap&(heap-1) != 0 {
				errs = append(errs, "--secure-heap must be a power of 2")
			}
			least := max(2, min(heap, int64(num("--secure-heap-min")), int64(math.MaxInt32)))
			o.values["--secure-heap-min"] = float64(least)
			if least&(least-1) != 0 {
				errs = append(errs, "--secure-heap-min must be a power of 2")
			}
		}
		if lp := str("--use-largepages"); lp != "off" && lp != "on" && lp != "silent" {
			errs = append(errs, "invalid value for --use-largepages")
		}
	}
	if t := str("--input-type"); t != "" && t != "commonjs" && t != "module" && t != "commonjs-typescript" &&
		t != "module-typescript" {
		errs = append(errs, `--input-type must be "module","commonjs", "module-typescript" or "commonjs-typescript"`)
	}
	if on("--check") && on("[has_eval_string]") {
		errs = append(errs, "either --check or --eval can be used, not both")
	}
	if u := str("--unhandled-rejections"); u != "" && u != "warn-with-error-code" && u != "throw" && u != "strict" &&
		u != "warn" && u != "none" {
		errs = append(errs, "invalid value for --unhandled-rejections")
	}
	if on("--tls-min-v1.3") && on("--tls-max-v1.2") {
		errs = append(errs, "either --tls-min-v1.3 or --tls-max-v1.2 can be used, not both")
	}
	if num("--heapsnapshot-near-heap-limit") < 0 {
		errs = append(errs, "--heapsnapshot-near-heap-limit must not be negative")
	}
	if t := str("--trace-require-module"); t != "" && t != "all" && t != "no-node-modules" {
		errs = append(errs, "invalid value for --trace-require-module")
	}
	if on("--test") {
		if str("--test-isolation") != "none" && str("--test-isolation") != "process" {
			errs = append(errs, "invalid value for --test-isolation")
		}
		if on("--check") {
			errs = append(errs, "either --test or --check can be used, not both")
		}
		if on("[has_eval_string]") {
			errs = append(errs, "either --test or --eval can be used, not both")
		}
		if on("--interactive") {
			errs = append(errs, "either --test or --interactive can be used, not both")
		}
		if paths, _ := o.values["--watch-path"].([]string); len(paths) > 0 {
			errs = append(errs, "--watch-path cannot be used in combination with --test")
		}
	}
	if on("--watch") {
		switch {
		case on("--check"):
			errs = append(errs, "either --watch or --check can be used, not both")
		case on("[has_eval_string]"):
			errs = append(errs, "either --watch or --eval can be used, not both")
		case on("--interactive"):
			errs = append(errs, "either --watch or --interactive can be used, not both")
		case on("--test-force-exit"):
			errs = append(errs, "either --watch or --test-force-exit can be used, not both")
		case !on("--test") && (len(rest) == 0 || rest[0] == ""):
			errs = append(errs, "--watch requires specifying a file")
		}
	}
	if !on("--cpu-prof") {
		if str("--cpu-prof-name") != "" {
			errs = append(errs, "--cpu-prof-name must be used with --cpu-prof")
		}
		if str("--cpu-prof-dir") != "" {
			errs = append(errs, "--cpu-prof-dir must be used with --cpu-prof")
		}
		if num("--cpu-prof-interval") != 1000 {
			errs = append(errs, "--cpu-prof-interval must be used with --cpu-prof")
		}
	}
	if on("--cpu-prof") && str("--cpu-prof-dir") == "" && str("--diagnostic-dir") != "" {
		o.values["--cpu-prof-dir"] = str("--diagnostic-dir")
	}
	if !on("--heap-prof") {
		if str("--heap-prof-name") != "" {
			errs = append(errs, "--heap-prof-name must be used with --heap-prof")
		}
		if str("--heap-prof-dir") != "" {
			errs = append(errs, "--heap-prof-dir must be used with --heap-prof")
		}
		if num("--heap-prof-interval") != 512*1024 {
			errs = append(errs, "--heap-prof-interval must be used with --heap-prof")
		}
	}
	if on("--heap-prof") && str("--heap-prof-dir") == "" && str("--diagnostic-dir") != "" {
		o.values["--heap-prof-dir"] = str("--diagnostic-dir")
	}
	if on("--debug") {
		errs = append(errs, "[DEP0062]: `node --debug` and `node --debug-brk` are invalid. Please use `node --inspect` "+
			"and `node --inspect-brk` instead.")
	}
	if uid := str("--inspect-publish-uid"); uid != "" {
		for dest := range strings.SplitSeq(uid, ",") {
			if dest != "stderr" && dest != "http" {
				errs = append(errs, "--inspect-publish-uid destination can be stderr or http")
			}
		}
	}
	return errs
}

// Exit statuses node ends with before any JavaScript runs (ExitCode in src/node_exit_code.h).
const (
	ExitGenericUserError    = 1
	ExitInvalidCommandLine  = 9
	ExitInvalidCommandLine2 = 12
)

// CommandLine is what node makes of a process's command line before any JavaScript runs.
type CommandLine struct {
	Options *Options
	// Rest is the arguments after the options: the main module and its arguments.
	Rest []string
	// Env is the --env-file variables, which process.env gets where the environment lacks them.
	Env []dotenv.Entry
	// Messages are the lines node prints on stderr as it reads the command line, before Errors.
	Messages []string
	// Errors are node's refusals of the command line, which it prints each as "<argv0>: <error>",
	// then exits with ExitCode.
	Errors   []string
	ExitCode int
	// Exit is set when node ends as it reads the command line, with ExitCode, after it prints
	// Messages and then Stdout: V8's help, when node's options for V8 set --help.
	Exit   bool
	Stdout string
}

// processGlobalArgs is ProcessGlobalArgsInternal: a parse of args into o, then the CVEs to revert
// (node 23 has none), --disable-proto's mode, and the parse's options for V8, which V8 takes as it
// takes its command line (EngineFlag) while node reports the ones it leaves as bad options.
func (c *CommandLine) processGlobalArgs(args []string, env bool) []string {
	o := c.Options
	start := len(o.EngineArgs)
	var rest []string
	if len(c.Errors) == 0 {
		rest, c.Errors = o.Parse(args, env)
	} else {
		// Node's parse takes no option once there is an error, and checks the options as they are.
		rest = args
		c.Errors = append(c.Errors, o.check(rest, false)...)
	}
	if len(c.Errors) > 0 {
		c.ExitCode = ExitInvalidCommandLine
		return rest
	}
	if reverts, _ := o.values["--security-revert"].([]string); len(reverts) > 0 {
		c.Errors, c.ExitCode = []string{"Error: Attempt to revert an unknown CVE [" + reverts[0] + "]"}, ExitInvalidCommandLine2
		return rest
	}
	if p, _ := o.values["--disable-proto"].(string); p != "delete" && p != "throw" && p != "" {
		c.Errors, c.ExitCode = []string{"invalid mode passed to --disable-proto"}, ExitInvalidCommandLine2
		return rest
	}
	engineArgs := slices.Clone(o.EngineArgs[start:])
	if !slices.Contains(engineArgs, "--no-harmony-import-attributes") {
		engineArgs = append(engineArgs, "--harmony-import-attributes")
	}
	if slices.Contains(engineArgs, "--abort-on-uncaught-exception") ||
		slices.Contains(engineArgs, "--abort_on_uncaught_exception") {
		o.values["--abort-on-uncaught-exception"] = true
	}
	values, messages, left := parseEngineFlags(engineArgs, true)
	if o.engine == nil {
		o.engine = newEngineFlags()
	}
	o.engine.start(values)
	c.Messages = append(c.Messages, messages...)
	if values["help"] == true {
		c.Stdout, c.Exit = o.engine.help(false), true
		return rest
	}
	for _, arg := range left {
		c.Errors = append(c.Errors, "bad option: "+arg)
	}
	if len(c.Errors) > 0 {
		c.ExitCode = ExitInvalidCommandLine
	}
	return rest
}

// EngineFlag is the value a V8 flag (its name without dashes) was given, nil for one not given: a
// bool, an int64 (int), a uint64 (uint, uint64, size_t), a float64 (float) or a string.
func (o *Options) EngineFlag(name string) any {
	if o == nil {
		return nil
	}
	return o.engine.get(name)
}

// SplitNodeOptions is ParseNodeOptionsEnvVar: NODE_OPTIONS' arguments, split at spaces outside
// double quotes, a backslash in quotes escaping the character after it.
func SplitNodeOptions(s string) ([]string, string) {
	var args []string
	inString, newArg := false, true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && inString:
			if i+1 == len(s) {
				return args, "invalid value for NODE_OPTIONS (invalid escape)\n"
			}
			i++
			c = s[i]
		case c == ' ' && !inString:
			newArg = true
			continue
		case c == '"':
			inString = !inString
			continue
		}
		if newArg {
			args = append(args, string(c))
			newArg = false
		} else {
			args[len(args)-1] += string(c)
		}
	}
	if inString {
		return args, "invalid value for NODE_OPTIONS (unterminated string)\n"
	}
	return args, ""
}

// ParseCommandLine is node's reading of a process's command line (InitializeNodeWithArgs), args
// the arguments after the program name, h the process's host: the options the environment gives
// (HandleEnvOptions), the --env-file files, the --experimental-config-file file, NODE_OPTIONS (the
// environment's, else the env files' and the config file's), then args.
func ParseCommandLine(args []string, h *hostos.Host) *CommandLine {
	o, err := NewOptions()
	if err != nil {
		return &CommandLine{Options: &Options{values: map[string]any{}, process: newProcessData()}, Rest: args, Errors: []string{err.Error()},
			ExitCode: ExitInvalidCommandLine}
	}
	c := &CommandLine{Options: o}
	o.handleEnvOptions(h.LookupEnv)
	var nodeOptions string
	envFiles := envFilesOf(args)
	if len(envFiles) > 0 {
		store := map[string]string{}
		for _, f := range envFiles {
			content, err := readHostFile(h, f.path)
			switch {
			case err == errOpen && f.optional:
				c.Messages = append(c.Messages, f.path+" not found. Continuing without it.")
				continue
			case err == errOpen:
				c.Errors = append(c.Errors, f.path+": not found")
				continue
			case err != nil:
				c.Errors = append(c.Errors, f.path+": invalid format")
				continue
			}
			for _, e := range dotenv.Parse(content) {
				store[e.Key] = e.Value
			}
		}
		for _, k := range slices.Sorted(maps.Keys(store)) {
			c.Env = append(c.Env, dotenv.Entry{Key: k, Value: store[k]})
		}
		if v, ok := store["NODE_OPTIONS"]; ok {
			nodeOptions = v
		}
	}
	if path, ok := configFileOf(args); ok {
		nodeOptions += c.readConfigFile(h, path)
	}
	if v, ok := h.LookupEnv("NODE_OPTIONS"); ok || nodeOptions != "" {
		if ok {
			nodeOptions = v
		}
		envArgs, serr := SplitNodeOptions(nodeOptions)
		if serr != "" {
			c.Errors = append(c.Errors, serr)
		}
		if len(c.Errors) > 0 {
			c.ExitCode = ExitInvalidCommandLine
			c.Rest = args
			return c
		}
		if c.processGlobalArgs(envArgs, true); len(c.Errors) > 0 || c.Exit {
			c.Rest = args
			return c
		}
	}
	c.Rest = c.processGlobalArgs(args, false)
	return c
}

// handleEnvOptions is HandleEnvOptions: the options environment variables set.
func (o *Options) handleEnvOptions(lookup func(string) (string, bool)) {
	get := func(name string) string { v, _ := lookup(name); return v }
	o.setBool("--pending-deprecation", get("NODE_PENDING_DEPRECATION") == "1")
	o.setBool("--preserve-symlinks", get("NODE_PRESERVE_SYMLINKS") == "1")
	o.setBool("--preserve-symlinks-main", get("NODE_PRESERVE_SYMLINKS_MAIN") == "1")
	if s, _ := o.values["--redirect-warnings"].(string); s == "" {
		o.values["--redirect-warnings"] = get("NODE_REDIRECT_WARNINGS")
	}
}

type envFile struct {
	path     string
	optional bool
}

// envFilesOf is Dotenv::GetDataFromArgs: the files --env-file and --env-file-if-exists name
// anywhere in args before a `--`.
func envFilesOf(args []string) []envFile {
	var files []envFile
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg != "--env-file" && !strings.HasPrefix(arg, "--env-file=") && arg != "--env-file-if-exists" &&
			!strings.HasPrefix(arg, "--env-file-if-exists=") {
			continue
		}
		optional := strings.HasPrefix(arg, "--env-file-if-exists")
		if _, path, ok := strings.Cut(arg, "="); ok {
			files = append(files, envFile{path, optional})
		} else if i+1 < len(args) {
			files = append(files, envFile{args[i+1], optional})
		} else {
			break
		}
	}
	return files
}

// errOpen is readHostFile's error for a file it cannot open.
var errOpen = errors.New("cannot open")

// readHostFile is the contents of a file of h's, errOpen when it cannot be opened (node tells the two
// failures apart).
func readHostFile(h *hostos.Host, path string) (string, error) {
	f, err := h.FS.Open(path)
	if err != nil {
		return "", errOpen
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err
}

// configFileOf is ConfigReader::GetDataFromArgs: the file --experimental-config-file names, else
// node.config.json with --experimental-default-config-file.
func configFileOf(args []string) (string, bool) {
	const flag, defaultFile = "--experimental-config-file", "--experimental-default-config-file"
	hasDefault := false
	for i, arg := range args {
		switch {
		case arg == flag:
			if i+1 < len(args) {
				return args[i+1], true
			}
		case strings.HasPrefix(arg, flag):
			if len(arg) > len(flag) && arg[len(flag)] == '=' {
				return arg[len(flag)+1:], true
			}
		case strings.HasPrefix(arg, defaultFile):
			hasDefault = true
		}
	}
	if hasDefault {
		return "node.config.json", true
	}
	return "", false
}

// readConfigFile is ConfigReader::ParseConfig and AssignNodeOptions: the config file's nodeOptions
// as NODE_OPTIONS, each after a space. What node prints of the file joins c.Messages, its errors
// c.Errors.
func (c *CommandLine) readConfigFile(h *hostos.Host, path string) string {
	options, msg, failed := configNodeOptions(h, path)
	if msg != "" {
		c.Messages = append(c.Messages, msg)
	}
	switch failed {
	case errOpen:
		c.Errors = append(c.Errors, path+": not found")
	case nil:
	default:
		c.Errors = append(c.Errors, path+": invalid content")
	}
	var acc strings.Builder
	for _, opt := range options {
		acc.WriteString(" " + opt)
	}
	split, serr := SplitNodeOptions(acc.String())
	if serr != "" {
		c.Errors = append(c.Errors, serr)
	}
	if len(split) != len(options) {
		c.Errors = append(c.Errors, "The number of NODE_OPTIONS doesn't match the number of flags in the config file")
	}
	return acc.String()
}

// errInvalidConfig is configNodeOptions' error for a file whose content node refuses.
var errInvalidConfig = errors.New("invalid content")

// configNodeOptions is the options a config file's nodeOptions object gives, each as --name=value
// (one for each item of a list), up to a value node refuses, and the message node prints.
func configNodeOptions(h *hostos.Host, path string) (options []string, msg string, err error) {
	f, err := h.FS.Open(path)
	if err != nil {
		_, _, text := UVError(err)
		return nil, "Cannot read configuration from " + path + ": " + text, errOpen
	}
	content, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		_, _, text := UVError(err)
		return nil, "Cannot read configuration from " + path + ": " + text, errOpen
	}
	if !json.Valid(content) {
		return nil, "Can't parse " + path, errInvalidConfig
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(content, &root) != nil {
		return nil, "Root value unexpected not an object for " + path + "\n", errInvalidConfig
	}
	raw, ok := firstField(content, "nodeOptions")
	if !ok {
		return nil, "", nil
	}
	fields, ok := objectFields(raw)
	if !ok {
		return nil, `"nodeOptions" value unexpected for ` + path + "\n", errInvalidConfig
	}
	types := map[string]string{}
	for _, e := range EnvOptionsInputType() {
		types[e[0]] = e[1]
	}
	table, terr := optionTable()
	if terr != nil {
		return nil, "", terr
	}
	for _, field := range fields {
		name := "--" + field.key
		if _, ok := types[name]; !ok {
			return options, "Unknown or not allowed option " + field.key, errInvalidConfig
		}
		invalid := "Invalid value for " + name
		typ := table.info[name].Type
		// Go reads a null as any type; simdjson's getters refuse it.
		if typ != kNoOp && typ != kV8Option && string(field.value) == "null" {
			return options, invalid, errInvalidConfig
		}
		var s string
		var u uint64
		var n int64
		var b bool
		switch typ {
		case kBoolean:
			if json.Unmarshal(field.value, &b) != nil {
				return options, invalid, errInvalidConfig
			}
			options = append(options, name+"="+strconv.FormatBool(b))
		case kStringList:
			var list []string
			if json.Unmarshal(field.value, &list) == nil && field.value[0] == '[' {
				for _, item := range list {
					options = append(options, name+"="+item)
				}
			} else if json.Unmarshal(field.value, &s) == nil {
				options = append(options, name+"="+s)
			} else {
				return options, invalid, errInvalidConfig
			}
		case kString:
			if json.Unmarshal(field.value, &s) != nil {
				return options, invalid, errInvalidConfig
			}
			options = append(options, name+"="+s)
		case kInteger:
			if json.Unmarshal(field.value, &n) != nil {
				return options, invalid, errInvalidConfig
			}
			options = append(options, name+"="+strconv.FormatInt(n, 10))
		case kHostPort, kUInteger:
			if json.Unmarshal(field.value, &u) != nil {
				return options, invalid, errInvalidConfig
			}
			options = append(options, name+"="+strconv.FormatUint(u, 10))
		case kNoOp:
			return options, "No-op flag " + name + " is currently not supported", errInvalidConfig
		case kV8Option:
			return options, "V8 flag " + name + " is currently not supported", errInvalidConfig
		}
	}
	return options, "", nil
}

type jsonField struct {
	key   string
	value json.RawMessage
}

// objectFields is a JSON object's fields in their order, false for a value that is no object.
func objectFields(raw json.RawMessage) ([]jsonField, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	var fields []jsonField
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, false
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, false
		}
		fields = append(fields, jsonField{k.(string), v})
	}
	return fields, true
}

// firstField is the value of the first field named key of the JSON object content, as simdjson's
// lookup finds it.
func firstField(content []byte, key string) (json.RawMessage, bool) {
	fields, _ := objectFields(content)
	for _, f := range fields {
		if f.key == key {
			return f.value, true
		}
	}
	return nil, false
}

type optionsKey struct{}

// WithOptions is the engine option that makes o a Runtime's options.
func WithOptions(o *Options) js.Option { return js.WithData(optionsKey{}, o) }

// SetOptions makes o r's options.
func SetOptions(r *js.Runtime, o *Options) { r.SetData(optionsKey{}, o) }

// perProcessOptions are the options and aliases of node's PerProcessOptionsParser
// (src/node_options.cc), which a Worker shares with its process and its own parse does not know.
var perProcessOptions = map[string]bool{
	"--title": true, "--trace-event-categories": true, "--trace-event-file-pattern": true,
	"--trace-events-enabled": true, "--v8-pool-size": true, "--zero-fill-buffers": true,
	"--debug-arraybuffer-allocations": true, "--disable-proto": true, "--node-snapshot": true,
	"--snapshot-blob": true, "--security-revert": true, "--security-reverts": true, "--completion-bash": true,
	"--help": true, "-h": true, "--version": true, "-v": true, "--v8-options": true, "--report-compact": true,
	"--report-dir": true, "--report-directory": true, "--report-filename": true, "--report-on-fatalerror": true,
	"--icu-data-dir": true, "--openssl-config": true, "--tls-cipher-list": true, "--use-openssl-ca": true,
	"--use-system-ca": true, "--use-bundled-ca": true, "[ssl_openssl_cert_store]": true, "--enable-fips": true,
	"--force-fips": true, "--secure-heap": true, "--secure-heap-min": true, "--openssl-legacy-provider": true,
	"--openssl-shared-config": true, "--use-largepages": true, "--trace-sigint": true, "--node-memory-debug": true,
	"--experimental-sea-config": true, "--run": true, "--disable-wasm-trap-handler": true,
}

// WorkerOptions is Worker::New's options of a Worker whose parent has the options parent and the
// environment parentEnv: with env or execArgv given, the options of a fresh environment, the
// parent's per-process ones, as env's variables (HandleEnvOptions, NODE_OPTIONS) and execArgv (else
// the parent's) set them; without, a copy of the parent's. It returns the Worker's options, its
// process.execArgv, and the errors node gives as the Worker's invalidNodeOptions (env's
// NODE_OPTIONS, only when env is given) or invalidExecArgv.
func WorkerOptions(parent *Options, parentEnv, env func(string) (string, bool), envGiven bool, execArgv []string,
	execGiven bool) (o *Options, execArgvOut, invalidNodeOptions, invalidExecArgv []string) {
	if !envGiven && !execGiven {
		o = parent.Clone()
		return o, slices.Clone(parent.ExecArgv), nil, nil
	}
	o, err := NewOptions()
	if err != nil {
		return parent.Clone(), nil, nil, []string{err.Error()}
	}
	o.engine, o.process = parent.engine, parent.process
	keepProcess := func(from *Options) {
		for k := range perProcessOptions {
			if v, ok := from.values[k]; ok {
				o.values[k] = v
			}
			if v, ok := from.values["--no"+k[1:]]; ok {
				o.values["--no"+k[1:]] = v
			}
		}
	}
	keepProcess(parent)
	o.handleEnvOptions(env)
	if nodeOptions, ok := env("NODE_OPTIONS"); ok {
		args, serr := SplitNodeOptions(nodeOptions)
		var errs []string
		if parentOptions, ok := parentEnv("NODE_OPTIONS"); serr != "" {
			errs = []string{serr}
		} else if ok && parentOptions == nodeOptions {
			// The parent's NODE_OPTIONS: its per-process options parse, into options of no one's.
			_, errs = o.parse(args, true, false)
			keepProcess(parent)
		} else {
			_, errs = o.parse(args, true, true)
		}
		if len(errs) > 0 && envGiven {
			return o, nil, errs, nil
		}
	}
	if !execGiven {
		execArgv = parent.ExecArgv
	}
	o.ExecArgv = nil
	start := len(o.EngineArgs)
	_, errs := o.parse(execArgv, false, true)
	if len(errs) > 0 {
		return o, o.ExecArgv, nil, errs
	}
	if invalid := o.EngineArgs[start:]; len(invalid) > 0 && execGiven {
		return o, o.ExecArgv, nil, slices.Clone(invalid)
	}
	return o, o.ExecArgv, nil, nil
}

// RuntimeOptions are r's options: SetOptions', or a command line's that gives none.
func RuntimeOptions(r *js.Runtime) *Options {
	if o, ok := r.Data(optionsKey{}).(*Options); ok {
		return o
	}
	o, err := NewOptions()
	if err != nil {
		return &Options{values: map[string]any{}, process: newProcessData()}
	}
	SetOptions(r, o)
	return o
}
