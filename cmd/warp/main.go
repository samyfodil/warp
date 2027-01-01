// Command warp runs JavaScript and Python with the warp engine (docs/56).
//
//	warp py [CPython's options] [-c cmd | -m mod | file | -] [args...]
//	                             run Python with CPython's command line (also: warp python, or warp
//	                             run through a link named python, python3 or python3.12)
//	warp js [flags] <script.js | app.wjs | -> [args...]
//	                             run JavaScript (also: warp javascript)
//	warp node [flags] [node's options] [app.js | -e code | -] [args...]
//	                             run a Node.js program with node's command line (also: warp js
//	                             -node): NODE_OPTIONS, node's options and V8's, after warp's flags
//	warp <file> [args...]        run a file in the language its extension, .warp header or #! line
//	                             names; Python's own options (-c, -I, -X...) or `-m module` choose
//	                             Python, warp's flags (-e, -tier...) JavaScript
//	warp -o app.wjs app.js       compile without running (-o prog.wpy prog.py for Python)
//	warp build [-o app.warp] <entry>
//	                             compile a project, the entry and every module it reaches, into one
//	                             archive (docs/61)
//	warp build [dir]             build the project as its package.json says (the build script, then
//	                             the archive of what the start script runs), in dir or the current one
//	warp app.warp [args...]      run an archive
//
// JavaScript flags (warp js):
//
//	-e <src>     evaluate <src> instead of reading a file
//	-m           treat the source as a MODULE rather than a script
//	-print       print the completion value (implied by -e)
//	-tier <t>    aot (default) | jit | bytecode — aot links machine code for every
//	             function as its unit loads, jit only for hot functions; both fall
//	             back to bytecode on a platform with no backend
//	-o <file>    write the compiled artifact to <file> instead of running: .wjs for
//	             JavaScript, .wpy for Python (the header names the language too)
//	-mem <MiB>   arena size, default 256
//	-compile-cache <dir>
//	             with -node, where compiled modules are kept and read back on the next run (default:
//	             warp/units in the user's cache directory; warp py takes -X compile_cache=<dir>)
//	-node        run the file as node does: the main module (CommonJS, or an ES module when it is
//	             .mjs or under "type": "module"), with require, import and the core modules of
//	             github.com/samyfodil/warp/nodejs (fs, path, events, util, url, buffer, process, console, crypto),
//	             timers and the event loop; the exit status is node's (1 after an uncaught exception)
//
// Python takes warp's settings as -X options: -X mem=<MiB>.
//
// Exit status is 0 on success, 1 on an uncaught JS exception (reported to stderr
// as `Uncaught <Name>: <message>`), and 2 on a usage, parse, compile or I/O error
// — so a shell can tell "your program threw" apart from "your program is not
// valid JavaScript", which a single non-zero status cannot express. Python's are CPython's: 1 after
// an uncaught exception or a SyntaxError, SystemExit's code, 2 for a bad command line.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/js"
)

const (
	exitThrew = 1 // the program ran and raised an uncaught exception
	exitUsage = 2 // it never ran: bad flags, unreadable file, parse or compile error
)

// perfNamed is whether the process writes a perf map, by -perf-map or node's --perf-basic-prof: the
// map then names warp's own code once it has moved onto huge pages (hugeTextLater).
var perfNamed atomic.Bool

func main() {
	lang, args := chooseLang(os.Args[0], os.Args[1:])
	switch lang {
	case langPy:
		os.Exit(pyMain(progName(os.Args[0], lang), os.Args, args))
	case langNode:
		os.Exit(jsMain(append([]string{"-node"}, args...)))
	case langBuild:
		os.Exit(buildMain(args))
	case langArchive:
		hugeTextLater()
		code, err := runArchive(args[0], args[1:], 256, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warp:", err)
		}
		os.Exit(code)
	}
	os.Exit(jsMain(args))
}

// jsMain runs `warp js` with args (after the program name and the subcommand) and returns the exit
// status.
func jsMain(args []string) int {
	fs := flag.NewFlagSet("warp", flag.ExitOnError)
	var (
		evalSrc  = fs.String("e", "", "evaluate this source instead of reading a file")
		asModule = fs.Bool("m", false, "treat the source as a module, not a script")
		doPrint  = fs.Bool("print", false, "print the completion value")
		tier     = fs.String("tier", "aot", "execution tier: aot (baseline machine code for every function; bytecode where there is no backend) | jit (machine code for hot functions) | bytecode")
		memMiB   = fs.Int("mem", 256, "arena size in MiB")
		asNode   = fs.Bool("node", false, "run the file as a Node.js program (require, core modules, event loop)")
		outPath  = fs.String("o", "", "write the compiled artifact (.wjs or .wpy) instead of running")
		cacheDir = fs.String("compile-cache", "", "with -node, keep compiled modules in this directory (default: warp/units in the user's cache directory; Python takes -X compile_cache=DIR)")
		perfMap  = fs.Bool("perf-map", false, "name the machine code for Linux perf in /tmp/perf-PID.map (and each function's opcode counts in /tmp/perf-PID.ops, its instructions' code offsets in /tmp/perf-PID.pcs)")
		tier2    = fs.String("tier2", "", "with -tier aot or jit, compile hot functions again with this second-tier compiler (relink; default: none)")
		shapes   = fs.Bool("shapes", true, "give objects hidden classes (docs/45; -shapes=false leaves them off)")
		jitStats = fs.Bool("jitstats", false, "on exit, print the instructions machine code handed to Go, by op and callee, on stderr")
		gen      = fs.Bool("gen", true, "collect JavaScript garbage by generations (docs/82; -gen=false collects the whole heap every time; Python always does)")
		inc      = fs.Bool("incremental", true, "mark JavaScript garbage in steps between the program's own and sweep it lazily (docs/83; -incremental=false collects in one pause; Python takes -X incremental=0)")
		bigPages = fs.Bool("largepages", true, "on Linux, move warp's own code onto 2 MiB pages once the process has run two seconds: fewer instruction TLB misses for a long-running server, for about 22 MiB more memory once moved (-largepages=false keeps 4 KiB pages)")
	)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: warp py [option] ... [-c cmd | -m mod | file | -] [arg] ...\n       warp js [flags] <script.js | app.wjs | -> [args...]\n       warp node [flags] [node's options] [app.js | -e code | -] [args...]\n       warp <file> [args...]\n       warp -o <app.wjs | prog.wpy> <source>\n\nJavaScript flags:\n")
		fs.PrintDefaults()
	}
	nodeArgs := []string(nil)
	if i := nodeArgsStart(fs, args); i >= 0 {
		args, nodeArgs = args[:i], args[i:]
	}
	fs.Parse(args)
	perfNamed.Store(*perfMap)

	if *asNode {
		if *bigPages {
			hugeTextLater()
		}
		return mainNode(*evalSrc, *asModule, *doPrint, *outPath, *tier, *memMiB, *cacheDir, *perfMap, *tier2, *shapes, *jitStats, *gen, *inc, nodeArgs)
	}
	if rest := fs.Args(); *evalSrc == "" && len(rest) > 0 && (*outPath != "" || isPython(rest[0])) {
		if *outPath != "" {
			if err := build(rest[0], *outPath, *asModule); err != nil {
				fmt.Fprintln(os.Stderr, "warp:", err)
				return exitUsage
			}
			return 0
		}
		// warp's flags before a Python file: the same run as warp py -X mem=... file, -mem only when
		// given (Python's arena defaults to pyMaxMemMiB).
		var pyArgs []string
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "mem" {
				pyArgs = append(pyArgs, "-X", fmt.Sprintf("mem=%d", *memMiB))
			}
		})
		if !*shapes {
			pyArgs = append(pyArgs, "-X", "shapes=0")
		}
		if !*bigPages {
			pyArgs = append(pyArgs, "-X", "largepages=0")
		}
		pyArgs = append(pyArgs, rest...)
		return pyMain("warp", os.Args, pyArgs)
	}
	if *bigPages {
		hugeTextLater()
	}

	src, name, err := readSource(*evalSrc, fs.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "warp:", err)
		return exitUsage
	}
	// -e is an expression the user typed; printing its value is the only way to see it.
	if *evalSrc != "" {
		*doPrint = true
	}

	opts := []jsruntime.Option{}
	switch *tier {
	case "bytecode":
	case "aot", "native":
		opts = append(opts, jsruntime.WithNative())
	case "jit":
		opts = append(opts, jsruntime.WithJIT())
	default:
		fmt.Fprintf(os.Stderr, "warp: unknown -tier %q (want aot, jit or bytecode)\n", *tier)
		return exitUsage
	}
	if *perfMap {
		opts = append(opts, jsruntime.WithPerfMap(hostos.Real()))
	}
	if *tier2 != "" {
		opts = append(opts, jsruntime.WithTier2(*tier2))
	}
	if !*shapes {
		opts = append(opts, jsruntime.WithoutShapes())
	}
	if *jitStats {
		opts = append(opts, jsruntime.WithHandoffCensus())
	}
	if *gen {
		opts = append(opts, jsruntime.WithGenerational())
	}
	if *inc {
		opts = append(opts, jsruntime.WithIncrementalMarking())
	}

	var code int
	if filepath.Ext(name) == ".wjs" {
		art, lerr := loadArtifact(name)
		if code, err = exitUsage, lerr; lerr == nil {
			code, err = runArtifact(art, *doPrint, *memMiB, opts)
		}
	} else {
		code, err = run(src, name, *asModule, *doPrint, *memMiB, opts)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "warp:", err)
	}
	return code
}

// nodeArgsStart is where node's command line starts in args, after warp's flags, when they include
// -node: at the first argument that is not one of warp's flags, or is one of the flags -node does not
// take (-e, -m, -print, -o), which are node's there. It is -1 without -node.
func nodeArgsStart(fs *flag.FlagSet, args []string) int {
	asNode := false
	i := 0
	for i < len(args) {
		arg := args[i]
		if len(arg) < 2 || arg[0] != '-' || arg == "--" {
			break
		}
		name, _, hasValue := strings.Cut(strings.TrimPrefix(arg[1:], "-"), "=")
		f := fs.Lookup(name)
		if f == nil || asNode && notNodeFlags[name] {
			break
		}
		asNode = asNode || name == "node"
		i++
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !hasValue && !(ok && b.IsBoolFlag()) {
			i++
		}
	}
	if !asNode {
		return -1
	}
	return min(i, len(args))
}

// notNodeFlags are warp js's flags that do not shape a node program.
var notNodeFlags = map[string]bool{"e": true, "m": true, "print": true, "o": true}

// mainNode is main for -node: warp's flags that shape the engine, then node's command line args.
func mainNode(evalSrc string, asModule, doPrint bool, outPath, tier string, memMiB int, cacheDir string, perfMap bool, tier2 string, shapes, jitStats, gen, inc bool, args []string) int {
	if evalSrc != "" || asModule || doPrint || outPath != "" {
		fmt.Fprintln(os.Stderr, "warp: -node takes node's command line after warp's flags: give -e, -p and the like there; -m and -o do not apply")
		return exitUsage
	}
	var opts []js.Option
	if _, off := os.LookupEnv("NODE_DISABLE_COMPILE_CACHE"); !off {
		opts = append(opts, js.WithCompileCache(cacheDir))
	}
	switch tier {
	case "bytecode":
		opts = append(opts, js.WithInterpreterOnly())
	case "aot", "native":
	case "jit":
		opts = append(opts, js.WithJIT())
	default:
		fmt.Fprintf(os.Stderr, "warp: -node runs on -tier aot, jit or bytecode, not %q\n", tier)
		return exitUsage
	}
	if perfMap {
		opts = append(opts, js.WithPerfMap())
	}
	if tier2 != "" {
		opts = append(opts, js.WithTier2(tier2))
	}
	if !shapes {
		opts = append(opts, js.WithoutShapes())
	}
	if jitStats {
		opts = append(opts, js.WithHandoffCensus())
	}
	opts = append(opts, js.WithGenerational(gen), js.WithIncrementalMarking(inc))
	code, err := runNode(args, memMiB, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warp:", err)
	}
	return code
}

// readSource resolves the three input forms to (source, display name). The display name is what a
// parse error is reported against, so it is the real path when there is one.
func readSource(evalSrc string, args []string) (string, string, error) {
	if evalSrc != "" {
		if len(args) > 0 {
			return "", "", errors.New("-e takes the source as its value; do not also pass a file")
		}
		return evalSrc, "<eval>", nil
	}
	if len(args) == 0 {
		flag.Usage()
		return "", "", errors.New("no input")
	}
	if args[0] == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", "", fmt.Errorf("reading stdin: %w", err)
		}
		return string(b), "<stdin>", nil
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return "", "", err
	}
	abs, aerr := filepath.Abs(args[0])
	if aerr != nil {
		abs = args[0]
	}
	return string(b), abs, nil
}

// run compiles and executes one unit, returning the process exit status. It is split out from main so
// every failure path returns rather than calling os.Exit, which would skip the deferred arena release.
func run(src, name string, asModule, doPrint bool, memMiB int, opts []jsruntime.Option) (int, error) {
	prog, perr := parser.Parse(name, src)
	if asModule {
		prog, perr = parser.ParseModule(name, src)
	}
	if perr != nil {
		return exitUsage, perr
	}
	art, cerr := compiler.Compile(prog)
	if asModule {
		art, cerr = compiler.CompileModule(prog)
	}
	if cerr != nil {
		return exitUsage, cerr
	}
	return runArtifact(art, doPrint, memMiB, opts)
}

// runArtifact executes a compiled JavaScript artifact.
func runArtifact(art *bytecode.Artifact, doPrint bool, memMiB int, opts []jsruntime.Option) (int, error) {
	if err := mem.CheckSizes(memMiB<<20, 1<<17); err != nil {
		return exitUsage, err
	}
	// The command line is the embedder that lets a program reach the system.
	v := jsruntime.New(mem.New(memMiB<<20, 1<<17), append([]jsruntime.Option{jsruntime.WithHost(hostos.Real())}, opts...)...)
	defer func() {
		printCensus(v.HandoffCensus())
		if s, ok := v.Tier2Stats(); ok && v.HandoffCensus() != nil {
			printTier2(s)
		}
	}()
	if err := v.LoadProgram(art); err != nil {
		return exitUsage, err
	}
	if err := v.InstallBuiltins(); err != nil {
		return exitUsage, err
	}

	res, rerr := v.Run()
	if rerr != nil {
		var te *jsruntime.ThrownError
		if errors.As(rerr, &te) {
			fmt.Fprintln(os.Stderr, "Uncaught "+describe(v, te.Value))
			return exitThrew, nil
		}
		return exitUsage, rerr // an ENGINE failure (OOM, unsupported), not a JS throw
	}
	if doPrint {
		fmt.Println(v.ToString(res))
	}
	return 0, nil
}

// printCensus prints a handoff census (-jitstats) on stderr, the commonest first; nothing for none.
func printCensus(census map[string]int) {
	if census == nil {
		return
	}
	keys := slices.Collect(maps.Keys(census))
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(census[b]-census[a], strings.Compare(a, b)) })
	total := 0
	for _, k := range keys {
		total += census[k]
	}
	fmt.Fprintf(os.Stderr, "warp: %d handoffs\n", total)
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, "%12d  %s\n", census[k], k)
	}
}

// printTier2 prints what the second tier did (-jitstats with -tier2) on stderr.
func printTier2(s jsruntime.Tier2Stats) {
	fmt.Fprintf(os.Stderr, "warp: tier 2: %d warm, %d hot, %d installed, %d declined (%d panics), %d reverted, %d reoptimized; %d entries, %d OSR\n",
		s.Recording, s.Queued, s.Installed, s.Declined, s.Panics, s.Reverted, s.Reoptimized, s.Entries, s.OSR)
	fmt.Fprintf(os.Stderr, "warp: tier 2: %d inlined sites; %d deopts out of inlined bodies (%d past the stack limit), %d bails\n",
		s.Inlined, s.FrameExits, s.Overflows, s.Bails)
	fmt.Fprintf(os.Stderr, "warp: tier 2: %d birth exits, %d births with no object, %d objects made by deopts\n", s.Births, s.Virtual, s.Materialized)
	printHistogram("calls not built in", s.Refused)
	printHistogram("declines", s.Declines)
	printHistogram("reverts", s.Reverts)
	printHistogram("deopts by origin op", s.Deopts)
}

// printHistogram prints -jitstats' count by key h on stderr, the commonest first; nothing for none.
func printHistogram(what string, h map[string]uint64) {
	if len(h) == 0 {
		return
	}
	keys := slices.Collect(maps.Keys(h))
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(cmp.Compare(h[b], h[a]), strings.Compare(a, b)) })
	fmt.Fprintf(os.Stderr, "warp: tier 2 %s:\n", what)
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, "%12d  %s\n", h[k], k)
	}
}

// describe renders a thrown value the way a host would report it: "Name: message" for an Error, and
// the plain stringification for a thrown non-error (JS permits `throw 1`).
func describe(v *jsruntime.VM, val value.Value) string {
	name, nerr := v.GetProperty(val, "name")
	msg, merr := v.GetProperty(val, "message")
	if nerr != nil || merr != nil || !name.IsString() {
		return v.ToString(val)
	}
	n, m := v.ToString(name), v.ToString(msg)
	if m == "" {
		return n
	}
	return n + ": " + m
}
