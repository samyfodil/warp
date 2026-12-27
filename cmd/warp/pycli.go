package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	pycompiler "github.com/samyfodil/warp/internal/py/compiler"
	pyparser "github.com/samyfodil/warp/internal/py/parser"
	pyruntime "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/warp/internal/unitcache"
)

// `warp py` takes CPython's command line (Modules/main.c, Python/getopt.c and Python/initconfig.c):
// its options, -c, -m, a file or - for standard input, the REPL when there is none, and the PYTHON*
// environment variables unless -E or -I. warp's own settings are -X options: -X mem=<MiB>.

const pyUsageLine = "usage: %s [option] ... [-c cmd | -m mod | file | -] [arg] ...\n"

const pyHelp = `Options (and corresponding environment variables):
-b     : issue warnings about str(bytes_instance), str(bytearray_instance)
         and comparing bytes/bytearray with str. (-bb: issue errors)
-B     : don't write .pyc files on import; also PYTHONDONTWRITEBYTECODE=x
-c cmd : program passed in as string (terminates option list)
-d     : turn on parser debugging output (for experts only, only works on
         debug builds); also PYTHONDEBUG=x
-E     : ignore PYTHON* environment variables (such as PYTHONPATH)
-h     : print this help message and exit (also -? or --help)
-i     : inspect interactively after running script; forces a prompt even
         if stdin does not appear to be a terminal; also PYTHONINSPECT=x
-I     : isolate Python from the user's environment (implies -E and -s)
-m mod : run library module as a script (terminates option list)
-O     : remove assert and __debug__-dependent statements; add .opt-1 before
         .pyc extension; also PYTHONOPTIMIZE=x
-OO    : do -O changes and also discard docstrings; add .opt-2 before
         .pyc extension
-P     : don't prepend a potentially unsafe path to sys.path; also
         PYTHONSAFEPATH
-q     : don't print version and copyright messages on interactive startup
-s     : don't add user site directory to sys.path; also PYTHONNOUSERSITE=x
-S     : don't imply 'import site' on initialization
-u     : force the stdout and stderr streams to be unbuffered;
         this option has no effect on stdin; also PYTHONUNBUFFERED=x
-v     : verbose (trace import statements); also PYTHONVERBOSE=x
         can be supplied multiple times to increase verbosity
-V     : print the Python version number and exit (also --version)
         when given twice, print more information about the build
-W arg : warning control; arg is action:message:category:module:lineno
         also PYTHONWARNINGS=arg
-x     : skip first line of source, allowing use of non-Unix forms of #!cmd
-X opt : set implementation-specific option; -X mem=<MiB> sets warp's arena
         size, -X accelerators=0 disables the native accelerator modules (_json,
         _heapq, _functools, ...), hot functions run as machine code unless
         -X native=0 (-X native=eager: every function from its first run), -X jitstats
         prints on exit what that linked and ran, -X shapes=0 gives instances
         dictionaries in place of hidden classes, warp's code moves onto 2 MiB
         pages once the process has run two seconds (Linux) unless -X largepages=0,
         a full collection marks in steps between the program's own unless
         -X incremental=0,
         -X compile_cache=<dir> keeps compiled code (the standard library, the
         modules __pycache__ stubs name, the script with the modules it links)
         in dir (default: warp/units in the user's cache directory);
         -X pycache_prefix=PATH writes .pyc files to a parallel tree under PATH
--check-hash-based-pycs always|default|never:
         control how Python invalidates hash-based .pyc files
--help-env      : print help about Python environment variables and exit
--help-xoptions : print help about implementation-specific -X options and exit
--help-all      : print complete help information and exit

Arguments:
file   : program read from script file
-      : program read from stdin (default; interactive mode if a tty)
arg ...: arguments passed to program in sys.argv[1:]
`

// pyOptions is a parsed `warp py` command line.
type pyOptions struct {
	cfg            pyruntime.Config
	rewarn         func(warn func(category, msg string, lineno int) (bool, error)) error
	command        *string
	module         *string
	file           string // the script, or "-" for standard input; "" for none
	args           []string
	help           bool
	version        int
	inspect        bool // -i
	header         bool // the version and copyright lines CPython's interactive start prints
	memMiB         int
	noAccelerators bool
	noNative       bool
	nativeEager    bool
	jitStats       bool
	noShapes       bool
	largePages     bool
	incremental    bool
	cacheDir       string         // -X compile_cache; "" is unitcache.DefaultDir
	xPycache       *string        // -X pycache_prefix's value, "" without one
	envPycache     string         // PYTHONPYCACHEPREFIX
	units          *unitcache.Dir // the unit store runtimeOptions opened, flushed by runPy
	progName       string
}

type pyUsageError struct{ msg string }

func (e *pyUsageError) Error() string { return e.msg }

// pyMaxMemMiB is the largest arena a 32-bit reference addresses, and the default: CPython sets no
// limit of its own, and the arena takes memory only as the program uses it.
const pyMaxMemMiB = 4095

// parsePy reads CPython's options from args, which follow the program name; env reads an
// environment variable.
func parsePy(progName string, args []string, env func(string) (string, bool)) (*pyOptions, error) {
	o := &pyOptions{memMiB: pyMaxMemMiB, progName: progName, incremental: true, largePages: true}
	f := &o.cfg.Flags
	var warn []string
	i := 0
	needArg := func(opt byte, cluster string, j int) (string, error) {
		if j+1 < len(cluster) {
			return cluster[j+1:], nil
		}
		if i+1 < len(args) {
			i++
			return args[i], nil
		}
		return "", &pyUsageError{fmt.Sprintf("Argument expected for the -%c option", opt)}
	}
options:
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			i++
			break options
		case a == "-" || !strings.HasPrefix(a, "-"):
			break options
		case strings.HasPrefix(a, "--"):
			name, val, hasVal := strings.Cut(a[2:], "=")
			switch name {
			case "help", "help-env", "help-xoptions", "help-all":
				o.help = true
			case "version":
				o.version++
			case "check-hash-based-pycs":
				if !hasVal {
					if i+1 >= len(args) {
						return nil, &pyUsageError{"Argument expected for the --check-hash-based-pycs option"}
					}
					i++
					val = args[i]
				}
				if val != "always" && val != "default" && val != "never" {
					return nil, &pyUsageError{"--check-hash-based-pycs must be one of 'default', 'always', or 'never'"}
				}
				o.cfg.CheckHashPycs = val
			default:
				return nil, &pyUsageError{fmt.Sprintf("unknown option %s", a)}
			}
			continue
		}
		for j := 1; j < len(a); j++ {
			switch c := a[j]; c {
			case 'b':
				f.BytesWarning++
			case 'B':
				f.DontWriteBytecode = 1
			case 'c', 'm':
				v, err := needArg(c, a, j)
				if err != nil {
					return nil, err
				}
				if c == 'c' {
					o.command = &v
				} else {
					o.module = &v
				}
				i++
				break options
			case 'd':
				f.Debug++
			case 'E':
				f.IgnoreEnvironment = 1
			case 'h', '?':
				o.help = true
			case 'i':
				o.inspect = true
				f.Inspect, f.Interactive = 1, 1
			case 'I':
				f.Isolated, f.IgnoreEnvironment, f.NoUserSite, f.SafePath = 1, 1, 1, 1
			case 'O':
				f.Optimize++
			case 'P':
				f.SafePath = 1
			case 'q':
				f.Quiet = 1
			case 'R', 't':
			case 'J':
				return nil, &pyUsageError{"-J is reserved for Jython"}
			case 's':
				f.NoUserSite = 1
			case 'S':
				f.NoSite = 1
			case 'u':
				o.cfg.Unbuffered = true
			case 'v':
				f.Verbose++
			case 'V':
				o.version++
			case 'W', 'X':
				v, err := needArg(c, a, j)
				if err != nil {
					return nil, err
				}
				if c == 'W' {
					warn = append(warn, v)
				} else if err := o.xOption(v); err != nil {
					return nil, err
				}
				j = len(a)
			case 'x':
				o.cfg.SkipFirstLine = true
			default:
				return nil, &pyUsageError{fmt.Sprintf("Unknown option: -%c", c)}
			}
		}
	}
	if o.command == nil && o.module == nil && i < len(args) {
		o.file = args[i]
		i++
	}
	o.args = args[i:]
	if f.IgnoreEnvironment == 0 {
		if err := o.fromEnv(env, &warn); err != nil {
			return nil, err
		}
	}
	o.cfg.WarnOptions = warn
	return o, nil
}

// xOption records -X opt, reading warp's own and the ones CPython checks.
func (o *pyOptions) xOption(v string) error {
	o.cfg.XOptions = append(o.cfg.XOptions, v)
	name, val, hasVal := strings.Cut(v, "=")
	f := &o.cfg.Flags
	switch name {
	case "mem":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 || n > pyMaxMemMiB {
			return &pyUsageError{fmt.Sprintf("-X mem: %q is not a size in MiB up to %d", val, pyMaxMemMiB)}
		}
		o.memMiB = n
	case "accelerators":
		// warp's own: the native accelerator modules (_json, _heapq, _bisect, _operator, _functools),
		// on unless -X accelerators=0.
		o.noAccelerators = hasVal && val == "0"
	case "native":
		// warp's own: the program's functions run on the baseline tier (docs/75) once hot unless
		// -X native=0; from their first run with -X native=eager.
		o.noNative = hasVal && val == "0"
		o.nativeEager = val == "eager"
	case "jitstats":
		// warp's own: on exit, what the baseline tier linked and ran, on stderr.
		o.jitStats = true
	case "shapes":
		// warp's own: instances take hidden classes (docs/45) unless -X shapes=0.
		o.noShapes = hasVal && val == "0"
	case "largepages":
		// warp's own: the process's code moves onto 2 MiB pages once it has run two seconds unless
		// -X largepages=0.
		o.largePages = !hasVal || val != "0"
	case "incremental":
		// warp's own: a full collection marks in steps between the program's own (docs/83) unless
		// -X incremental=0.
		o.incremental = !hasVal || val != "0"
	case "pycache_prefix":
		o.xPycache = &val
	case "compile_cache":
		// warp's own: the directory of the unit store (default unitcache.DefaultDir).
		o.cacheDir = val
	case "dev":
		f.DevMode = 1
	case "utf8":
		f.UTF8Mode = 1
		if hasVal {
			if val != "0" && val != "1" {
				return &pyUsageError{"invalid -X utf8 option value"}
			}
			f.UTF8Mode, _ = strconv.Atoi(val)
		}
	case "warn_default_encoding":
		f.WarnDefaultEncoding = 1
	case "int_max_str_digits":
		n, err := strconv.Atoi(val)
		if err != nil || n != 0 && n < 640 {
			return &pyUsageError{"-X int_max_str_digits: invalid limit; must be >= 640 or 0 for unlimited."}
		}
		f.IntMaxStrDigits = n
	}
	return nil
}

// fromEnv applies the PYTHON* variables CPython reads (Python/initconfig.c).
func (o *pyOptions) fromEnv(env func(string) (string, bool), warn *[]string) error {
	f := &o.cfg.Flags
	level := func(name string, dst *int) {
		if v, ok := env(name); ok && v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				n = 1
			}
			*dst = max(*dst, n)
		}
	}
	set := func(name string, dst *int) {
		if v, ok := env(name); ok && v != "" {
			*dst = 1
		}
	}
	level("PYTHONOPTIMIZE", &f.Optimize)
	level("PYTHONDEBUG", &f.Debug)
	level("PYTHONVERBOSE", &f.Verbose)
	set("PYTHONINSPECT", &f.Inspect)
	set("PYTHONDONTWRITEBYTECODE", &f.DontWriteBytecode)
	o.envPycache, _ = env("PYTHONPYCACHEPREFIX")
	set("PYTHONNOUSERSITE", &f.NoUserSite)
	set("PYTHONSAFEPATH", &f.SafePath)
	set("PYTHONDEVMODE", &f.DevMode)
	set("PYTHONWARNDEFAULTENCODING", &f.WarnDefaultEncoding)
	if v, ok := env("PYTHONUNBUFFERED"); ok && v != "" {
		o.cfg.Unbuffered = true
	}
	if v, ok := env("PYTHONUTF8"); ok && v != "" {
		if v != "0" && v != "1" {
			return &pyUsageError{"invalid PYTHONUTF8 environment variable value"}
		}
		f.UTF8Mode, _ = strconv.Atoi(v)
	}
	if v, ok := env("PYTHONINTMAXSTRDIGITS"); ok && v != "" && f.IntMaxStrDigits == 0 {
		n, err := strconv.Atoi(v)
		if err != nil || n != 0 && n < 640 {
			return &pyUsageError{"PYTHONINTMAXSTRDIGITS: invalid limit; must be >= 640 or 0 for unlimited."}
		}
		f.IntMaxStrDigits = n
	}
	if v, ok := env("PYTHONHASHSEED"); ok && v != "" && v != "random" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil || n > 4294967295 {
			return &pyUsageError{`PYTHONHASHSEED must be "random" or an integer in range [0; 4294967295]`}
		}
		seed := uint32(n)
		o.cfg.HashSeed = &seed
	}
	if v, ok := env("PYTHONPATH"); ok && v != "" {
		o.cfg.PythonPath = filepath.SplitList(v)
	}
	if v, ok := env("PYTHONWARNINGS"); ok && v != "" {
		var ws []string
		for _, w := range strings.Split(v, ",") {
			if w = strings.TrimSpace(w); w != "" {
				ws = append(ws, w)
			}
		}
		*warn = append(ws, *warn...)
	}
	return nil
}

// pyMain runs `warp py` with args (after the program name and the subcommand) and returns the exit
// status. origArgv is the whole command line, for sys.orig_argv.
func pyMain(progName string, origArgv, args []string) int {
	o, err := parsePy(progName, args, os.LookupEnv)
	if err != nil {
		var ue *pyUsageError
		if errors.As(err, &ue) {
			fmt.Fprint(os.Stderr, textMode(fmt.Sprintf("%s\n"+pyUsageLine+"Try `%s -h' for more information.\n", ue.msg, progName, progName)))
		}
		return exitUsage
	}
	switch {
	case o.help:
		fmt.Print(textMode(fmt.Sprintf(pyUsageLine, progName) + pyHelp))
		return 0
	case o.version == 1:
		fmt.Print(textMode("Python 3.12.3\n"))
		return 0
	case o.version > 1:
		fmt.Print(textMode("Python " + pyruntime.Version() + "\n"))
		return 0
	}
	if o.largePages {
		hugeTextLater()
	}
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	o.cfg.Executable = exe
	switch {
	case exe == "":
	case pyPlatform() == "win32":
		// CPython's Windows layout: the executable sits in the prefix.
		o.cfg.Prefix = filepath.Dir(exe)
	default:
		o.cfg.Prefix = filepath.Dir(filepath.Dir(exe))
	}
	o.cfg.OrigArgv = origArgv
	stdinTTY := isTerminal(os.Stdin)
	f := &o.cfg.Flags
	runsCode := o.command != nil || o.module != nil || o.file != "" && o.file != "-"
	o.header = f.Quiet == 0 && (f.Verbose > 0 || !runsCode && (stdinTTY || f.Interactive != 0))
	var art *bytecode.Artifact
	switch {
	case o.command != nil:
		o.cfg.Argv = append([]string{"-c"}, o.args...)
		o.pathZero("")
		if art, err = o.compilePy(*o.command, "<string>", o.cfg.SkipFirstLine, o.cfg.Flags.Optimize); err != nil {
			return reportCompile(err, "<string>", *o.command)
		}
	case o.module != nil:
		cwd, err := os.Getwd()
		if err != nil {
			cwd = "."
		}
		o.cfg.Argv = append([]string{"-m"}, o.args...)
		o.pathZero(cwd)
		art, _ = o.compilePy("", "<run_path>", false, o.cfg.Flags.Optimize)
	case o.file != "" && o.file != "-":
		o.cfg.Argv = append([]string{o.file}, o.args...)
		if o.cfg.Flags.SafePath != 0 {
			o.cfg.NoPathZero = true
		}
		if strings.HasSuffix(o.file, ".wpy") {
			if art, err = loadArtifact(o.file); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", progName, err)
				return exitUsage
			}
			break
		}
		b, err := os.ReadFile(o.file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: can't open file %s: [Errno 2] %v\n", progName, strconv.Quote(o.file), err)
			return exitUsage
		}
		if art, err = o.compilePyFile(string(b), o.file, o.cfg.SkipFirstLine, o.cfg.Flags.Optimize); err != nil {
			return reportCompile(err, o.file, string(b))
		}
	default:
		o.cfg.Argv = append([]string{o.file}, o.args...)
		if o.file == "" {
			o.cfg.Argv[0] = ""
		}
		o.pathZero("")
		if o.file == "" && (stdinTTY || o.inspect) {
			o.cfg.Flags.Interactive = 1
			art, _ = o.compilePy("", "<stdin>", false, o.cfg.Flags.Optimize)
			return runPy(o, art, func(r *pyruntime.Runtime) error { return r.Interact() })
		}
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", progName, err)
			return exitUsage
		}
		if art, err = o.compilePy(string(b), "<stdin>", o.cfg.SkipFirstLine, o.cfg.Flags.Optimize); err != nil {
			return reportCompile(err, "<stdin>", string(b))
		}
	}
	if o.module != nil {
		name := *o.module
		return runPy(o, art, func(r *pyruntime.Runtime) error { return r.RunModule(name) })
	}
	return runPy(o, art, func(r *pyruntime.Runtime) error { return r.Run() })
}

func (o *pyOptions) pathZero(p string) {
	if o.cfg.Flags.SafePath != 0 {
		o.cfg.NoPathZero = true
		return
	}
	o.cfg.PathZero = &p
}

// textMode is s as CPython writes it while it reads its command line, its standard streams still in
// the C runtime's text mode: \n is \r\n on Windows.
func textMode(s string) string {
	if pyPlatform() == "win32" {
		return strings.ReplaceAll(s, "\n", "\r\n")
	}
	return s
}

// pyPlatform is sys.platform for the host.
func pyPlatform() string {
	switch goruntime.GOOS {
	case "windows":
		return "win32"
	case "darwin", "linux", "freebsd", "openbsd", "netbsd":
		return goruntime.GOOS
	}
	return goruntime.GOOS
}

// isTerminal reports whether f is a character device, as isatty does for a terminal.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// compilePy compiles source run from a string, standard input or nothing (-m, the REPL): its imports
// resolve at run time.
func (o *pyOptions) compilePy(src, name string, skipFirst bool, optimize int) (*bytecode.Artifact, error) {
	if skipFirst {
		src = skipLine(src)
	}
	return o.compileWarned(func(opts pyparser.Options) (*bytecode.Artifact, error) {
		return pycompiler.CompileUnitWith(src, name, pycompiler.ModeExec, "", optimize, opts)
	})
}

// compilePyFile compiles a script, with the modules it imports that sit beside it or in the stdlib.
// The program is kept in the unit store, as importing keeps a module's code, and read back while
// the script and every module the loader found for it, or did not find, are as they were. A
// program that warns is compiled each time, so it warns again.
func (o *pyOptions) compilePyFile(src, path string, skipFirst bool, optimize int) (*bytecode.Artifact, error) {
	if skipFirst {
		src = skipLine(src)
	}
	load := pyLoader(path)
	st := unitcache.Open(hostos.Real(), o.cacheDir)
	spec := unitcache.Spec{Lang: bytecode.LangPy, Name: path, Source: src,
		Options: new(unitcache.Options).Str("program").Num(pycompiler.Generation).Num(uint64(optimize)).Bytes()}
	if art := unitcache.LoadLinked(st, spec, func(name string) unitcache.Dep {
		text, file, ok := load(name)
		return unitcache.DepOf(name, text, file, ok)
	}); art != nil {
		return art, nil
	}
	var rec unitcache.Recorder
	art, err := o.compileWarned(func(opts pyparser.Options) (*bytecode.Artifact, error) {
		rec = unitcache.Recorder{}
		return pycompiler.CompileWithOpts(src, path, func(name string) (string, string, bool) {
			text, file, ok := load(name)
			return rec.Record(name, text, file, ok)
		}, optimize, opts)
	})
	if err == nil && o.rewarn == nil && o.cfg.Flags.DontWriteBytecode == 0 {
		unitcache.SaveLinked(st, spec, rec.Deps, art)
	}
	return art, err
}

// compileWarned compiles the program. Its compile-time warnings need the warnings module, which
// does not run yet: a program that warns is compiled again once the runtime has started, to issue
// them (pyruntime.Options.Rewarn).
func (o *pyOptions) compileWarned(compile func(pyparser.Options) (*bytecode.Artifact, error)) (*bytecode.Artifact, error) {
	warned := false
	art, err := compile(pyparser.Options{Warn: func(string, string, int) (bool, error) {
		warned = true
		return false, nil
	}})
	if err == nil && warned {
		o.rewarn = func(warn func(category, msg string, lineno int) (bool, error)) error {
			_, err := compile(pyparser.Options{Warn: warn})
			var se *pyparser.SyntaxError
			if errors.As(err, &se) {
				return se
			}
			return err
		}
	}
	return art, err
}

// skipLine blanks the first line, keeping line numbers (-x).
func skipLine(src string) string {
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		return "\n" + src[i+1:]
	}
	return ""
}

// reportCompile reports a program that does not compile and returns the exit status: CPython's
// SyntaxError report, status 1.
func reportCompile(err error, name, src string) int {
	var se *pyparser.SyntaxError
	if errors.As(err, &se) {
		fmt.Fprint(os.Stderr, syntaxReport(name, src, se))
		return exitThrew
	}
	fmt.Fprintln(os.Stderr, "warp:", err)
	return exitUsage
}

// runPy makes the runtime for o and runs it with run, returning the exit status.
func runPy(o *pyOptions, art *bytecode.Artifact, run func(*pyruntime.Runtime) error) int {
	resumeGC := pauseGC()
	defer resumeGC()
	opts := o.runtimeOptions()
	opts.StartedUp = resumeGC
	r, err := pyruntime.New(art, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warp:", err)
		return exitUsage
	}
	if o.header {
		// CPython's pymain_header, once the runtime is up.
		fmt.Fprintf(os.Stderr, "Python %s on %s\n", pyruntime.Version(), pyPlatform())
		if o.cfg.Flags.NoSite == 0 {
			fmt.Fprintln(os.Stderr, `Type "help", "copyright", "credits" or "license" for more information.`)
		}
	}
	stop := forwardSignals(r)
	err = run(r)
	stop()
	o.units.Flush()
	if o.jitStats {
		fmt.Fprintf(os.Stderr, "warp jit: compiled=%d native=%d handoffs=%d materialized=%d callsdone=%d resumed=%d owed=%d returned=%d collections=%d entries=%d quickstepped=%d dispatched=%d dispatchednative=%d\n",
			r.Stats.Linked, r.Stats.NativeRuns, r.Stats.Handoffs, r.Stats.Materialized, r.Stats.CallsDone, r.Stats.Resumed, r.Stats.Owed, r.Stats.Returned, r.Stats.Collections, r.Stats.Entries, r.Stats.QuickStepped, r.Stats.Dispatched, r.Stats.DispatchedNative)
		fmt.Fprint(os.Stderr, "warp jit: call handoffs:")
		for i, n := range r.Stats.CallHandoffs {
			fmt.Fprintf(os.Stderr, " %s=%d", pyruntime.CallReasonNames[i], n)
		}
		fmt.Fprintln(os.Stderr)
		for _, k := range slices.Sorted(maps.Keys(r.Stats.BuiltinHandoffs)) {
			fmt.Fprintf(os.Stderr, "warp jit: builtin handoffs: %s=%d\n", k, r.Stats.BuiltinHandoffs[k])
		}
		keys := slices.Sorted(maps.Keys(r.Stats.OpHandoffs))
		slices.SortStableFunc(keys, func(a, b string) int { return r.Stats.OpHandoffs[b] - r.Stats.OpHandoffs[a] })
		for _, k := range keys {
			fmt.Fprintf(os.Stderr, "warp jit: handoffs: %s=%d\n", k, r.Stats.OpHandoffs[k])
		}
		owed := slices.Sorted(maps.Keys(r.Stats.OwedExits))
		slices.SortStableFunc(owed, func(a, b string) int { return r.Stats.OwedExits[b] - r.Stats.OwedExits[a] })
		for _, k := range owed {
			fmt.Fprintf(os.Stderr, "warp jit: owed: %s=%d\n", k, r.Stats.OwedExits[k])
		}
		fmt.Fprint(os.Stderr, "warp jit: native builtins answered/declined:")
		for _, h := range r.NativeBuiltinHits() {
			fmt.Fprintf(os.Stderr, " %s=%d/%d", h.Name, h.Hits, h.Declines)
		}
		fmt.Fprintln(os.Stderr)
	}
	return pyExit(r, err)
}

// runtimeOptions are the runtime options o selects.
func (o *pyOptions) runtimeOptions() pyruntime.Options {
	o.cfg.PycachePrefix = o.envPycache
	if o.xPycache != nil {
		o.cfg.PycachePrefix = *o.xPycache
	}
	opts := pyruntime.Options{MemCap: o.memMiB << 20, Out: os.Stdout, Err: os.Stderr, In: os.Stdin, Config: o.cfg,
		NoAccelerators: o.noAccelerators, NoNative: o.noNative, NativeEager: o.nativeEager, CallStats: o.jitStats, NoShapes: o.noShapes, Host: hostos.Real(),
		Rewarn: o.rewarn, IncrementalMarking: o.incremental}
	o.units = unitcache.Open(opts.Host, o.cacheDir)
	opts.UnitStore = o.units
	return opts
}

// pyExit is the exit status a run's result asks for: SystemExit's code, 1 after an uncaught
// exception (Run reported it).
func pyExit(r *pyruntime.Runtime, err error) int {
	if err == nil {
		return 0
	}
	var se *pyruntime.SignalExit
	if errors.As(err, &se) {
		hostos.DieBySignal(se.Signal)
	}
	var pe *pyruntime.PyError
	if !errors.As(err, &pe) {
		if code, _, ok := r.ExitCode(err); ok {
			return code
		}
		fmt.Fprintln(os.Stderr, "warp:", err)
		return exitUsage
	}
	if pe.Type == "SystemExit" {
		code, _, _ := r.ExitCode(pe)
		return code
	}
	if pe.Type == "KeyboardInterrupt" {
		hostos.DieBySignal(2)
	}
	return exitThrew
}
