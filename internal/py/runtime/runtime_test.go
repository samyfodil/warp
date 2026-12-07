package runtime

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/warpfile"
)

type mode struct {
	name       string
	wpy        bool     // round-trip the artifact through a .wpy file first
	gcStress   bool     // collect at every call and back edge
	stressFull bool     // every stress collection a full one (Options.GCStressFull)
	verify     bool     // every stress collection checked (Options.GCStressVerify)
	pure       bool     // without the native accelerators, against name.want
	young      uintptr  // the allocation between collections the heap's pressure starts (mem.SetYoungBudgetForTest)
	only       []string // the programs the mode runs, when not all and not -stress.all
}

// The stress legs: gcstress keeps generations and checks a sample of its collections, gcstressverify
// checks every one of the same collections, and gcstressfull makes every collection a full one, over
// a sealed start-up heap. The last two cost several gcstress legs each, so by default they run a few
// programs, and -stress.all runs them on every one. genminor runs machine code, which the stress
// option's collection at every safe point keeps out, with a minor collection every young budget of
// allocation, each one checked.
var modes = []mode{
	{name: "interp"},
	{name: "wpy", wpy: true},
	{name: "gcstress", gcStress: true},
	{name: "gcstressverify", gcStress: true, verify: true, only: verifyPrograms},
	{name: "gcstressfull", gcStress: true, stressFull: true, only: stressPrograms},
	{name: "genminor", verify: true, young: 64 << 10},
	{name: "pure", pure: true},
}

var stressPrograms = []string{"asyncgens.py", "attrcache.py", "delchain.py", "finalizers.py", "generators.py", "nativeweak.py"}

// verifyPrograms adds to them programs whose stores into old containers the barriers cover.
var verifyPrograms = append(slices.Clip(stressPrograms), "unittestmod.py")

var stressAll = flag.Bool("stress.all", false, "run TestPrograms' gcstressverify and gcstressfull legs on every program")

// TestPrograms runs every testdata program on every mode and compares stdout with CPython's (the .want
// files). The accelerators are on except in the pure mode; a program whose output differs with them (a few
// messages, docs/56 §7.62) has name.accel.want, a standard CPython's, and name.want, CPython's with
// the accelerators blocked.
// testdata/unix holds the programs for Linux and macOS, testdata/<GOOS> those for one system. On Windows
// a program runs in UTF-8 mode, as its wants were recorded, and its output is compared with Windows'
// CPython's: name.windows.want (name.windows.accel.want) where that differs from the others, with
// Windows' line ends.
//
// The legs run in parallel (programLegs), each in a process of its own (programChild): no program sees
// another's working directory, signal handlers, descriptor numbers or child processes (resourcemod.py
// waits for any child). A gcstress leg costs a hundred interp legs, so those go first.
func TestPrograms(t *testing.T) {
	inChild := os.Getenv(programChild) != ""
	if inChild {
		exitWithParent(os.Getenv(programChild))
	}
	var legs programLegs
	files, _ := filepath.Glob("testdata/*.py")
	if len(files) == 0 {
		t.Fatal("no testdata")
	}
	if goruntime.GOOS == "linux" || goruntime.GOOS == "darwin" {
		more, _ := filepath.Glob("testdata/unix/*.py")
		files = append(files, more...)
	}
	more, _ := filepath.Glob("testdata/" + goruntime.GOOS + "/*.py")
	files = append(files, more...)
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		pureWant, err := programWant(file, ".windows.want", ".want")
		if err != nil {
			t.Fatal(err)
		}
		accelWant, err := programWant(file, ".windows.accel.want", ".accel.want", ".windows.want", ".want")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range modes {
			skip := m.only != nil && !*stressAll && !inChild && !slices.Contains(m.only, filepath.Base(file))
			want := accelWant
			if m.pure {
				want = pureWant
			}
			t.Run(filepath.Base(file)+"/"+m.name, func(t *testing.T) {
				if skip {
					t.Skipf("%s runs on %s; -stress.all runs it on every program", m.name, strings.Join(m.only, ", "))
				}
				if !inChild {
					done := legs.add(filepath.Base(file), m)
					t.Parallel()
					legs.start()
					res := <-done
					for _, line := range res.log {
						t.Log(line)
					}
					if res.err != nil {
						t.Fatal(res.err)
					}
					return
				}
				art, err := compiler.CompileWith(string(src), file, testLoader)
				if err != nil {
					t.Fatal(err)
				}
				// The .wpy mode runs the program from the file -o writes.
				if m.wpy {
					path := filepath.Join(t.TempDir(), "a.wpy")
					data, err := warpfile.EncodeCode(art)
					if err == nil {
						err = os.WriteFile(path, data, 0o644)
					}
					if err != nil {
						t.Fatal(err)
					}
					if data, err = os.ReadFile(path); err != nil {
						t.Fatal(err)
					}
					if art, err = warpfile.DecodeCode(data); err != nil {
						t.Fatal(err)
					}
				}
				if m.young != 0 {
					defer mem.SetYoungBudgetForTest(m.young)()
				}
				var out bytes.Buffer
				opts := Options{Out: &out, GCStress: m.gcStress, GCStressFull: m.stressFull, GCStressVerify: m.verify,
					NoAccelerators: m.pure, Host: hostos.Real()}
				if goruntime.GOOS == "windows" {
					opts.Config.Flags.UTF8Mode = 1
				}
				// gcstress collects at every call and back edge, so it runs as python -S: the program's
				// roots are what it tests, and the other modes import site.
				if m.gcStress {
					opts.Config.Flags.NoSite = 1
				}
				r, err := New(art, opts)
				if err != nil {
					t.Fatal(err)
				}
				if err := r.Run(); err != nil {
					if code, _, ok := r.ExitCode(err); !ok || code != 0 || !strings.Contains(err.Error(), "SystemExit") {
						t.Fatalf("run: %v", err)
					}
				}
				if out.String() != string(want) {
					t.Fatalf("output differs\n--- got\n%s--- want\n%s", out.String(), want)
				}
				if m.verify && r.Stats.Verified < r.Stats.MinorCollections {
					t.Fatalf("%d of %d minor collections checked", r.Stats.Verified, r.Stats.MinorCollections)
				}
				t.Logf("%+v", r.Stats)
			})
		}
	}
}

// programWant is the first of a program's want files with the given suffixes that this system has: the
// .windows ones only on Windows, where the output has Windows' line ends.
func programWant(file string, suffixes ...string) ([]byte, error) {
	base := strings.TrimSuffix(file, ".py")
	var err error
	for _, s := range suffixes {
		windows := strings.HasPrefix(s, ".windows.")
		if windows && goruntime.GOOS != "windows" {
			continue
		}
		var b []byte
		if b, err = os.ReadFile(base + s); err != nil {
			continue
		}
		if goruntime.GOOS == "windows" {
			b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
		}
		return b, nil
	}
	return nil, err
}

// programLegs runs TestPrograms' legs in child processes, as many at once as GOMAXPROCS: the gcstress
// legs first, so the longest legs do not end the run alone. Every leg is added before the first
// start, which runs once TestPrograms' body is done and its paused subtests resume.
type programLegs struct {
	once sync.Once
	legs []programLeg
}

type programLeg struct {
	base string
	mode mode
	done chan legResult
}

type legResult struct {
	log []string
	err error
}

func (p *programLegs) add(base string, m mode) <-chan legResult {
	done := make(chan legResult, 1)
	p.legs = append(p.legs, programLeg{base: base, mode: m, done: done})
	return done
}

func (p *programLegs) start() {
	p.once.Do(func() {
		next := make(chan programLeg, len(p.legs))
		for _, gcStress := range []bool{true, false} {
			for _, l := range p.legs {
				if l.mode.gcStress == gcStress {
					next <- l
				}
			}
		}
		close(next)
		for range goruntime.GOMAXPROCS(0) {
			go func() {
				for l := range next {
					log, err := runProgramChild(l.base, l.mode)
					l.done <- legResult{log, err}
				}
			}()
		}
	})
}

// programChild, set to the parent's process id, makes TestPrograms run its legs in its own process:
// the one runProgramChild starts.
const programChild = "WARP_PY_PROGRAM_CHILD"

// legTimeout bounds one leg's child process. A leg stuck past it ends with its own goroutine dump,
// which the parent reports; the parent's timeout would instead name the legs still waiting their turn.
// gcStressLegTimeout is a gcstress leg's: it collects at every call and back edge. With every
// collection a full one, v17dicts.py's took 46 minutes alone on a 4-core amd64 box and ran past 45 on
// CI's linux/arm64 and macOS runners; with minor collections it takes about 9 on a loaded one.
const (
	legTimeout         = 45 * time.Minute
	gcStressLegTimeout = 120 * time.Minute
)

// runProgramChild runs program base's leg in mode m in a child process of this test binary. It returns
// the leg's stats line and the child's CPU and wall time.
func runProgramChild(base string, m mode) ([]string, error) {
	timeout := legTimeout
	if m.gcStress {
		timeout = gcStressLegTimeout
	}
	if f := flag.Lookup("test.timeout"); f != nil {
		if d, err := time.ParseDuration(f.Value.String()); err == nil && d > 0 && d < timeout {
			timeout = d
		}
	}
	args := []string{"-test.run=^TestPrograms$/^" + regexp.QuoteMeta(base) + "$/^" + m.name + "$", "-test.v",
		"-test.timeout=" + timeout.String()}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), programChild+"="+strconv.Itoa(os.Getpid()))
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if err == nil && !bytes.Contains(out, []byte("--- PASS: TestPrograms/"+base+"/"+m.name+" ")) {
		err = errors.New("the leg did not run")
	}
	if err != nil {
		return nil, fmt.Errorf("%v (child ran %v)\n%s", err, time.Since(start).Round(time.Second), out)
	}
	var log []string
	for line := range strings.Lines(string(out)) {
		if _, stats, ok := strings.Cut(line, "{Collections:"); ok {
			log = append(log, "{Collections:"+strings.TrimSpace(stats))
		}
	}
	return append(log, fmt.Sprintf("cpu %v wall %v", cmd.ProcessState.UserTime()+cmd.ProcessState.SystemTime(),
		time.Since(start).Round(time.Millisecond))), nil
}

// exitWithParent ends this process once parent, the test binary that started it, is gone (killed by
// its -test.timeout, say): reparented, a leg would otherwise run on to its own timeout.
func exitWithParent(parent string) {
	go func() {
		for range time.Tick(100 * time.Millisecond) {
			if strconv.Itoa(os.Getppid()) != parent {
				fmt.Fprintln(os.Stderr, "the parent test process is gone")
				os.Exit(2)
			}
		}
	}()
}

// TestProgramChildExitsWithParent kills a test process that started a program child and checks that
// the child ends too. Both inherit the write end of a pipe, so the read end sees EOF only once both
// are gone.
func TestProgramChildExitsWithParent(t *testing.T) {
	const probe = "WARP_PY_PARENT_PROBE"
	self := []string{"-test.run=^TestProgramChildExitsWithParent$"}
	switch os.Getenv(probe) {
	case "child":
		exitWithParent(os.Getenv("WARP_PY_PARENT_PID"))
		time.Sleep(time.Minute)
		return
	case "parent":
		cmd := exec.Command(os.Args[0], self...)
		cmd.Env = append(os.Environ(), probe+"=child", "WARP_PY_PARENT_PID="+strconv.Itoa(os.Getpid()))
		cmd.ExtraFiles = []*os.File{os.NewFile(3, "probe")}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println("started")
		time.Sleep(time.Minute)
		return
	}
	if goruntime.GOOS != "linux" && goruntime.GOOS != "darwin" {
		t.Skip("reparenting is how a child sees its parent go")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	parent := exec.Command(os.Args[0], self...)
	parent.Env = append(os.Environ(), probe+"=parent")
	parent.ExtraFiles = []*os.File{w}
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	line := make([]byte, 8)
	if _, err := io.ReadFull(out, line[:7]); err != nil || string(line[:7]) != "started" {
		t.Fatalf("parent: %q %v", line, err)
	}
	parent.Process.Kill()
	parent.Wait()
	r.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := r.Read(line); err != io.EOF {
		t.Fatalf("the child outlived its parent: %v", err)
	}
}

// TestErrors pins the Python exceptions these programs raise.
func TestErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"print(x)", "NameError: name 'x' is not defined"},
		{"def f():\n    if 0:\n        y = 1\n    return y\nf()", "UnboundLocalError: cannot access local variable 'y'"},
		{"print(1 // 0)", "ZeroDivisionError"},
		{"print(1 + 'a')", "TypeError: unsupported operand type(s) for +: 'int' and 'str'"},
		{"for i in range(1.5):\n    pass", "TypeError: 'float' object cannot be interpreted as an integer"},
		{"def f(a):\n    return a\nf(1, 2)", "TypeError: f() takes 1 positional argument but 2 were given"},
		{"def f(n):\n    return f(n + 1)\nf(0)", "RecursionError"},
		{"d = {}\nd['x']", "KeyError: 'x'"},
		{"[1][5]", "IndexError: list index out of range"},
		{"a, b = [1]", "ValueError: not enough values to unpack (expected 2, got 1)"},
		{"a, b = [1, 2, 3]", "ValueError: too many values to unpack (expected 2)"},
		{"a, b = 7", "TypeError: cannot unpack non-iterable int object"},
		{"x = {[]: 1}", "TypeError: unhashable type: 'list'"},
		{"[].foo()", "AttributeError: 'list' object has no attribute 'foo'"},
		{"5[0]", "TypeError: 'int' object is not subscriptable"},
		{"for x in 5:\n    pass", "TypeError: 'int' object is not iterable"},
		{"t = (1, 2)\nt[0] = 3", "TypeError: 'tuple' object does not support item assignment"},
		{"[1, 2][::0]", "ValueError: slice step cannot be zero"},
		{"[1, 2]['a':]", "TypeError: slice indices must be integers or None or have an __index__ method"},
		{"x = [1, 2, 3]\nx[::2] = [1]", "ValueError: attempt to assign sequence of size 1 to extended slice of size 2"},
		{"x = [1]\nx[:] = 5", "TypeError: can only assign an iterable"},
		{"x = (1, 2)\nx[0:1] = [3]", "TypeError: 'tuple' object does not support item assignment"},
		{"x = [1]\nx += 5", "TypeError: 'int' object is not iterable"},
		{"next(iter([]))", "StopIteration"},
		{"reversed(5)", "TypeError: 'int' object is not reversible"},
		{"zip([1], 5)", "TypeError: zip argument #2 must support iteration"},
		{"len(enumerate([]))", "TypeError: object of type 'enumerate' has no len()"},
		{"1 << -1", "ValueError: negative shift count"},
		{"1.5 & 1", "TypeError: unsupported operand type(s) for &: 'float' and 'int'"},
		{"0 ** -1", "ZeroDivisionError: 0.0 cannot be raised to a negative power"},
		{"pow(2, -1, 4)", "ValueError: base is not invertible for the given modulus"},
		{"~1.5", "TypeError: bad operand type for unary ~: 'float'"},
		{"list(1, 2)", "TypeError: list expected at most 1 argument, got 2"},
		{"{1}.remove(2)", "KeyError: 2"},
		{"set().pop()", "KeyError: 'pop from an empty set'"},
		{"{[1]}", "TypeError: unhashable type: 'list'"},
		{"{1} | [2]", "TypeError: unsupported operand type(s) for |: 'set' and 'list'"},
		{"s = {1}\ns |= [2]", "TypeError: unsupported operand type(s) for |=: 'set' and 'list'"},
		{"{1} < [1]", "TypeError: '<' not supported between instances of 'set' and 'list'"},
		{"s = {1, 2}\nfor x in s:\n    s.add(x + 5)", "RuntimeError: Set changed size during iteration"},
		{"x = 1\nx -= 'a'", "TypeError: unsupported operand type(s) for -=: 'int' and 'str'"},
		{"raise", "RuntimeError: No active exception to reraise"},
		{"raise ValueError('v') from 5", "TypeError: exception causes must derive from BaseException"},
		{"try:\n    1/0\nexcept ValueError:\n    pass", "ZeroDivisionError: division by zero"},
		{"try:\n    pass\nfinally:\n    raise KeyError('k')", "KeyError: 'k'"},
		{"(1).foo", "AttributeError: 'int' object has no attribute 'foo'"},
		{"int.foo", "AttributeError: type object 'int' has no attribute 'foo'"},
		{"isinstance(1, 2)", "TypeError: isinstance() arg 2 must be a type, a tuple of types, or a union"},
		{"type(None)()", "TypeError: cannot create 'NoneType' instances"},
		{"class X(list, dict):\n    pass", "TypeError: multiple bases have instance lay-out conflict"},
		{"class A:\n    pass\nclass B(A):\n    pass\nclass C(A, B):\n    pass", "TypeError: Cannot create a consistent method resolution order (MRO) for bases A, B"},
		{"class A:\n    def __init__(self):\n        return 1\nA()", "TypeError: __init__() should return None, not 'int'"},
		{"class A:\n    def __str__(self):\n        return 1\nstr(A())", "TypeError: __str__ returned non-string (type int)"},
		{"class A:\n    def __bool__(self):\n        return 1\nbool(A())", "TypeError: __bool__ should return bool, returned int"},
		{"class A:\n    def __len__(self):\n        return -1\nlen(A())", "ValueError: __len__() should return >= 0"},
		{"class A:\n    pass\nA() < A()", "TypeError: '<' not supported between instances of 'A' and 'A'"},
		{"class A:\n    pass\nA() + 1", "TypeError: unsupported operand type(s) for +: 'A' and 'int'"},
		{"class A:\n    pass\nA()()", "TypeError: 'A' object is not callable"},
		{"class A:\n    pass\nA.x", "AttributeError: type object 'A' has no attribute 'x'"},
		{"class A:\n    def m(self):\n        return 1\nA().m(2)", "TypeError: A.m() takes 1 positional argument but 2 were given"},
		{"def f():\n    def g():\n        nonlocal x\n    return g", "SyntaxError: no binding for nonlocal 'x' found"},
		{"nonlocal x", "SyntaxError: nonlocal declaration not allowed at module level"},
		{"def f():\n    def g():\n        return v\n    print(v)\n    v = 1\nf()", "UnboundLocalError: cannot access local variable 'v' where it is not associated with a value"},
		{"def f(a, a):\n    pass", "duplicate argument 'a' in function definition"},
		{"yield 1", "SyntaxError: 'yield' outside function"},
		{"def f():\n    from math import *", "SyntaxError: import * only allowed at module level"},
		{"import nosuch.sub", "ModuleNotFoundError: No module named 'nosuch'"},
		{"class A:\n    yield 1", "SyntaxError: 'yield' outside function"},
		{"def g():\n    yield 1\nx = g()\nnext(x)\nnext(x)", "StopIteration"},
		{"def g():\n    yield\ng().throw(5)", "TypeError: exceptions must be classes or instances deriving from BaseException, not int"},
		{"class A:\n    @property\n    def p(self):\n        return 1\nA().p = 2", "AttributeError: property 'p' of 'A' object has no setter"},
		{"def deco(f):\n    return 5\n@deco\ndef g():\n    pass\ng()", "TypeError: 'int' object is not callable"},
		// Too many keywords first, then the first one the constructor does not take in call order (a map
		// walk named any of them), naming the builtin type.
		{"ImportError('t', name='n', zz=1, yy=2, xx=3, ww=4)", "TypeError: ImportError() takes at most 3 keyword arguments (5 given)"},
		{"NameError('t', zz=1, yy=2)", "TypeError: NameError() takes at most 1 keyword argument (2 given)"},
		{"ImportError('t', name='n', zz=1, yy=2)", "TypeError: 'zz' is an invalid keyword argument for ImportError()"},
		{"AttributeError('t', zz=1, yy=2)", "TypeError: 'zz' is an invalid keyword argument for AttributeError()"},
		{"class E(ImportError):\n    def __init__(self):\n        super().__init__('m', path='p', zz=1, yy=2)\nE()", "TypeError: 'zz' is an invalid keyword argument for ImportError()"},
		{"ModuleNotFoundError('t', zz=1)", "TypeError: 'zz' is an invalid keyword argument for ImportError()"},
	} {
		art, err := compiler.Compile(c.src, "t.py")
		if err != nil {
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("%q: compile: %v", c.src, err)
			}
			continue
		}
		r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err = %v, want %q", c.src, err, c.want)
		}
	}
}

// TestConstantDefaultsStayConstant checks that a def whose defaults are all constants binds a function
// constant (the module body stores a LOADCONST of it), while a computed default makes a function cell.
func TestConstantDefaultsStayConstant(t *testing.T) {
	art, err := compiler.Compile("def f(x, a=1, b=-2.5, c='s', *, d=None):\n    return x\nn = 3\ndef g(x, a=n):\n    return x\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	body := art.Code[art.Funcs[0].Entry : art.Funcs[0].Entry+art.Funcs[0].Length]
	names := map[string]bool{}
	for pc := bytecode.InstrSize; pc < len(body); pc += bytecode.InstrSize {
		op, a, b, _ := bytecode.DecodeAt(body, pc)
		pop, pa, pb, _ := bytecode.DecodeAt(body, pc-bytecode.InstrSize)
		if op == bytecode.OpPySetGlobal && pop == bytecode.OpLoadConst && pa == b && art.Constants[pb].Kind == model.KFunc {
			names[art.Strings[a]] = true
		}
	}
	if !names["f"] || names["g"] {
		t.Fatalf("constant functions %v: want f and not g", names)
	}
}

// closeOnWrite is a writer that closes c at its first write.
type closeOnWrite chan struct{}

func (c closeOnWrite) Write(p []byte) (int, error) {
	select {
	case <-c:
	default:
		close(c)
	}
	return len(p), nil
}

// TestInterruptStopsLoop runs a loop that would take hours and stops it with Interrupt from another
// goroutine while that goroutine also forces collections: the back edge must deliver the interrupt.
func TestInterruptStopsLoop(t *testing.T) {
	art, err := compiler.Compile("def spin(n):\n    i = 0\n    while i < n:\n        i += 1\n    return i\nspin(3)\nprint(flush=True)\nspin(4611686018427387903)\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	// The program writes a line just before the long call, so the interrupt comes once it runs
	// whatever startup costs.
	started := make(chan struct{})
	r, err := New(art, Options{Host: hostos.Real(), Out: closeOnWrite(started)})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Run() }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("Run = %v before the long call", err)
	}
	deadline := time.After(50 * time.Millisecond)
	for wait := true; wait; {
		select {
		case <-deadline:
			wait = false
		default:
			goruntime.GC()
		}
	}
	r.Interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("Run = %v, want ErrInterrupted", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop ignored the interrupt")
	}
}

// TestInterruptStopsComprehension interrupts an interpreted comprehension whose filter rejects every
// item: a rejected item must still pass the loop's back edge, where the interrupt is checked.
func TestInterruptStopsComprehension(t *testing.T) {
	art, err := compiler.Compile("print(len([x for x in range(4611686018427387903) if x < 0]))\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Run() }()
	time.Sleep(50 * time.Millisecond)
	r.Interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("Run = %v, want ErrInterrupted", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the comprehension ignored the interrupt")
	}
}

// TestInterruptPassesHandlers interrupts a loop inside a bare except: an interrupt is not a Python
// exception, so no except clause can swallow it.
func TestInterruptPassesHandlers(t *testing.T) {
	// The interrupt lands on the loop's back edge inside the handler. The interrupt flag stays set, so
	// a swallowed interrupt would fire again at the next back edge or call: here there is none, and
	// the program would finish normally.
	src := "def spin():\n    try:\n        while True:\n            pass\n    except:\n        pass\nspin()\n"
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Run() }()
	time.Sleep(50 * time.Millisecond)
	r.Interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("Run = %v, want ErrInterrupted", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a handler swallowed the interrupt")
	}
}

// TestCollects runs loops that allocate far more big ints than the arena holds: the collector must
// reclaim the dead ones at the interpreter's safe points and keep the ones a frame still holds (keep's k
// and t, cells built at run time, read after hundreds of collections), including containers reached
// only through other containers, while the self-referencing lists each iteration builds are freed.
func TestCollects(t *testing.T) {
	src := "def grow(n):\n    b = 4611686018427387904\n    x = 0\n    for i in range(n):\n        x = b + i\n    return x\n" +
		"def count(n):\n    s = 0\n    for i in range(n):\n        s += i\n    return s\n" +
		"def keep(n):\n    k = 4611686018427387904 + 7\n    t = 'ab' + 'cd'\n    x = 0\n    for i in range(n):\n        x = k + i\n    return k - 4611686018427387904 + (t == 'abcd')\n" +
		"def lists(n):\n    keep = [1, 2]\n    d = {'k': 'v'}\n    t = []\n    for i in range(n):\n        t = [i, (i, str(i))]\n        c = [t]\n        c.append(c)\n    return keep[1] + len(d) + len(t) + t[1][0] + len(t[1][1])\n" +
		"def survive(n):\n    keep = []\n    byname = {}\n    for i in range(100):\n        keep.append((i, str(i) * 3))\n        byname[str(i)] = [i, str(i + 1)]\n" +
		"    junk = 0\n    for i in range(n):\n        junk = len([str(i) + 'x', (i, i)])\n    total = 0\n    for p in keep:\n        total += p[0] + len(p[1])\n" +
		"    for k in byname:\n        total += byname[k][0] + len(byname[k][1]) + len(k)\n    return total + junk\n"
	for _, m := range modes[:3] {
		// The loops run long enough for the 4 MB heap to fill and collect; gcstress collects at every
		// back edge anyway, so a hundredth of them (CPython's answers either way).
		run, want := "print(grow(400000), count(100000), keep(400000), lists(100000), survive(200000))\n",
			"4611686018427787903 4999950000 8 100009 10854\n"
		if m.gcStress {
			run, want = "print(grow(4000), count(1000), keep(4000), lists(1000), survive(2000))\n",
				"4611686018427391903 499500 8 1007 10854\n"
		}
		art, err := compiler.Compile(src+run, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out progOut
		r, err := New(art, Options{MemCap: 4 << 20, Out: &out, Host: hostos.Real(), GCStress: m.gcStress})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if got := out.String(); got != want {
			t.Errorf("%s: printed %q", m.name, got)
		}
		if r.Stats.Collections == 0 {
			t.Errorf("%s: never collected", m.name)
		}
	}
}

// testLoader finds a program's imported modules in testdata/pymods, then in the frozen stdlib.
func testLoader(name string) (string, string, bool) {
	for _, f := range []string{name + ".py", stdlib.FilePath(name)} {
		path := filepath.Join("testdata", "pymods", f)
		if b, err := os.ReadFile(path); err == nil {
			return string(b), path, true
		}
	}
	return compiler.FrozenLoader(name)
}
