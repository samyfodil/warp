// Package python embeds the Python engine (docs/58 §5): the counterpart of package js for
// Python. A Runtime is one interpreter with its own memory arena, modules and threads.
//
//	rt, err := python.New(python.WithHost(hostos.Real()))
//	if err != nil {
//		return err
//	}
//	defer rt.Close()
//	if err := rt.Exec("setup", "import json\nx = json.dumps({'a': 1})"); err != nil {
//		return err
//	}
//	x, err := rt.Get("x")
//
// A call into the runtime takes its GIL as the main thread and releases it on return, so the
// program's own threads run between calls. Calls are serialized; a Go function the program calls
// may call back into the runtime on the same goroutine.
package python

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/samyfodil/warp/hostmod"
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
	pyrt "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/warp/internal/unitcache"
)

// Config is CPython's start-up configuration: what its command line and environment give
// (sys.argv, sys.flags, -X options, the path, the hash seed).
type (
	Config = pyrt.Config
	Flags  = pyrt.Flags
)

type config struct {
	opts        pyrt.Options
	cache       bool
	cacheDir    string
	modules     map[string]func(*Module) error
	hostmods    *hostmod.Registry
	worldModule string
}

// Option configures a Runtime.
type Option func(*config)

// WithHost sets the operating system the program reaches (docs/57); without it the program is
// granted nothing.
func WithHost(h *hostos.Host) Option { return func(c *config) { c.opts.Host = h } }

// WithStdio sets the program's standard streams; a nil writer discards, a nil reader reads empty.
func WithStdio(in io.Reader, out, err io.Writer) Option {
	return func(c *config) { c.opts.In, c.opts.Out, c.opts.Err = in, out, err }
}

// WithMemoryLimit caps the arena, in bytes (default 1 GiB).
func WithMemoryLimit(n int) Option { return func(c *config) { c.opts.MemCap = n } }

// WithStackLimit caps the Python stack, in bytes.
func WithStackLimit(n int) Option { return func(c *config) { c.opts.MaxStack = n } }

// WithConfig sets CPython's start-up configuration.
func WithConfig(cfg Config) Option { return func(c *config) { c.opts.Config = cfg } }

// WithoutAccelerators makes imports use CPython's pure-Python modules where it has native
// accelerators (_json, _heapq, _bisect, ...).
func WithoutAccelerators() Option { return func(c *config) { c.opts.NoAccelerators = true } }

// WithIncrementalMarking sets whether a full collection marks the live objects in steps between the
// program's own and sweeps lazily, leaving it a pause of a rescan and the counts' marks (docs/83),
// on by default. Off, it marks and sweeps in one pause.
func WithIncrementalMarking(on bool) Option {
	return func(c *config) { c.opts.IncrementalMarking = on }
}

// ZZEagerCollection makes the Runtimes made from now on collect in one pause unless an option says
// otherwise (tests: the collector's other mode).
var ZZEagerCollection bool

// WithCompileCache keeps the compiled code of the standard library and the frozen modules in dir,
// and reads it back instead of compiling the same source again, in this process or a later one,
// as js.WithCompileCache keeps JavaScript's. An empty dir is unitcache.DefaultDir: warp/units in the
// user's cache directory. Without it they are compiled once per process. Imported files of the
// program keep their code in __pycache__ either way, as CPython does.
func WithCompileCache(dir string) Option {
	return func(c *config) {
		c.cache = true
		c.cacheDir = dir
	}
}

// WithMaxThreads bounds the threads the program may run besides the main one (default 256).
func WithMaxThreads(n int) Option { return func(c *config) { c.opts.MaxThreads = n } }

// WithModule adds a built-in module called name, which init fills when it is first imported.
func WithModule(name string, init func(*Module) error) Option {
	return func(c *config) {
		if c.modules == nil {
			c.modules = map[string]func(*Module) error{}
		}
		c.modules[name] = init
	}
}

// Runtime is one Python interpreter.
type Runtime struct {
	mu     sync.Mutex
	r      *pyrt.Runtime
	mark   int
	closed bool
	units  *unitcache.Dir // WithCompileCache's store, flushed by Close
	dead   *deadPins
	unpin  func(slot int) // dead.add, made once: a method value is an allocation each time it is taken
	args   []Value        // the arguments of the Go functions' calls, a stack
}

// deadPins are the slots of the Values Go dropped, to unpin. A pending cleanup's function and
// argument are roots, so the queue is apart from the Runtime: a Value the Runtime itself holds
// would otherwise keep the Runtime, and the queue, alive for good.
type deadPins struct {
	mu    sync.Mutex
	slots []int
	// any is set while slots holds one, for sweep to look without the lock.
	any atomic.Bool
}

// New makes a runtime and runs CPython's start-up: the import system, the codecs, the standard
// streams and, unless the configuration disables it, site.
func New(opts ...Option) (*Runtime, error) {
	var c config
	c.opts.IncrementalMarking = !ZZEagerCollection
	for _, o := range opts {
		o(&c)
	}
	art, err := compiler.Compile("", "<embedded>")
	if err != nil {
		return nil, err
	}
	rt := &Runtime{dead: &deadPins{}}
	rt.unpin = rt.dead.add
	if len(c.modules) > 0 {
		c.opts.Modules = map[string]func(pyrt.Value) error{}
		for name, init := range c.modules {
			c.opts.Modules[name] = func(mod pyrt.Value) error {
				if err := init(&Module{rt: rt, mod: mod}); err != nil {
					return rt.raise(err)
				}
				return nil
			}
		}
	}
	if c.hostmods != nil {
		world := c.worldModule
		if world == "" {
			world = "wit_world"
		}
		hw, err := newHostWorld(rt, c.hostmods, world)
		if err != nil {
			return nil, err
		}
		if c.opts.Modules == nil {
			c.opts.Modules = map[string]func(pyrt.Value) error{}
		}
		for name, init := range hw.modules() {
			if _, ok := c.opts.Modules[name]; ok {
				return nil, fmt.Errorf("python: module %s is both a Go module and a host module", name)
			}
			c.opts.Modules[name] = init
		}
	}
	if c.cache {
		h := c.opts.Host
		if h == nil {
			h = hostos.Real()
		}
		rt.units = unitcache.Open(h, c.cacheDir)
		c.opts.UnitStore = rt.units
	}
	r, err := pyrt.New(art, c.opts)
	if err != nil {
		return nil, err
	}
	rt.r = r
	if err := r.StartEmbedded(); err != nil {
		return nil, rt.convertErr(err)
	}
	// Start-up left the main thread holding the GIL; every call takes it from now on.
	r.Leave(0)
	return rt, nil
}

// enter starts a call into the runtime. A call from the goroutine holding the GIL, a Go function
// the program called calling back, goes on as part of the call running; any other locks the runtime,
// takes the GIL as the main thread, waiting for the call running to end, and releases the values Go
// dropped. outer is which, for leave.
func (rt *Runtime) enter() (bool, error) { return rt.enterAs(true) }

// enterCall is enter for a call that may run Go alone (Value.Call of a Go function): it calls
// Reentered itself on its ways into Python.
func (rt *Runtime) enterCall() (bool, error) { return rt.enterAs(false) }

func (rt *Runtime) enterAs(python bool) (outer bool, err error) {
	me := pyrt.Goroutine()
	if rt.r.HeldBy(me) {
		if python {
			rt.r.Reentered()
		}
		return false, nil
	}
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return false, ErrClosed
	}
	mark, err := rt.r.Enter(me)
	if err != nil {
		rt.mu.Unlock()
		return false, rt.convertErr(err)
	}
	rt.mark = mark
	rt.sweep()
	return true, nil
}

func (rt *Runtime) leave(outer bool) {
	if outer {
		rt.leaveOuter()
	}
}

func (rt *Runtime) leaveOuter() {
	// No Go function runs now, so arguments left here are of calls a panic unwound.
	if len(rt.args) != 0 && rt.r.Alone() {
		clear(rt.args)
		rt.args = rt.args[:0]
	}
	rt.r.Leave(rt.mark)
	rt.mu.Unlock()
}

// ErrClosed is what a call on a closed runtime returns.
var ErrClosed = errors.New("python: the runtime is closed")

// ErrInterrupted is what a call Interrupt stopped returns.
var ErrInterrupted = pyrt.ErrInterrupted

// Close runs CPython's shutdown (threading's _shutdown, the atexit handlers, the finalizers) and
// ends the runtime. It returns an *Exit when the shutdown raised SystemExit.
func (rt *Runtime) Close() error {
	outer, err := rt.enter()
	if err != nil {
		if errors.Is(err, ErrClosed) {
			return nil
		}
		return err
	}
	defer rt.leave(outer)
	err = rt.r.Close(nil)
	rt.closed = true
	if rt.units != nil {
		rt.units.Flush()
	}
	return rt.convertErr(err)
}

// Exec runs src, statements, in __main__; name is its file name in tracebacks.
func (rt *Runtime) Exec(name, src string) error {
	outer, err := rt.enter()
	if err != nil {
		return err
	}
	defer rt.leave(outer)
	return rt.convertErr(rt.r.Exec(name, src))
}

// Eval is the value of the expression src, evaluated in __main__.
func (rt *Runtime) Eval(src string) (Value, error) {
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	v, err := rt.r.Eval("<eval>", src)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(v), nil
}

// RunFile runs the file at path (read through the host) in __main__, as `python path` does.
func (rt *Runtime) RunFile(path string) error {
	outer, err := rt.enter()
	if err != nil {
		return err
	}
	defer rt.leave(outer)
	return rt.convertErr(rt.runFile(path))
}

func (rt *Runtime) runFile(path string) error {
	r := rt.r
	io, err := r.Import("io")
	if err != nil {
		return err
	}
	p, err := r.NewStr(path)
	if err != nil {
		return err
	}
	openCode, err := r.GetAttr(io, "open_code")
	if err != nil {
		return err
	}
	f, err := r.Call(openCode, []pyrt.Value{p}, nil, nil)
	if err != nil {
		return err
	}
	read, err := r.GetAttr(f, "read")
	if err != nil {
		return err
	}
	src, err := r.Call(read, nil, nil, nil)
	if close, cerr := r.GetAttr(f, "close"); cerr == nil {
		r.Call(close, nil, nil, nil)
	}
	if err != nil {
		return err
	}
	main, err := r.Main()
	if err != nil {
		return err
	}
	if err := r.SetAttr(main, "__file__", p); err != nil {
		return err
	}
	builtins, err := r.Import("builtins")
	if err != nil {
		return err
	}
	compile, err := r.GetAttr(builtins, "compile")
	if err != nil {
		return err
	}
	mode, err := r.NewStr("exec")
	if err != nil {
		return err
	}
	code, err := r.Call(compile, []pyrt.Value{src, p, mode}, nil, nil)
	if err != nil {
		return err
	}
	exec, err := r.GetAttr(builtins, "exec")
	if err != nil {
		return err
	}
	d, err := r.GetAttr(main, "__dict__")
	if err != nil {
		return err
	}
	_, err = r.Call(exec, []pyrt.Value{code, d}, nil, nil)
	return err
}

// RunModule runs module name as __main__, as `python -m name` does.
func (rt *Runtime) RunModule(name string) error {
	outer, err := rt.enter()
	if err != nil {
		return err
	}
	defer rt.leave(outer)
	r := rt.r
	runpy, err := r.Import("runpy")
	if err != nil {
		return rt.convertErr(err)
	}
	fn, err := r.GetAttr(runpy, "_run_module_as_main")
	if err != nil {
		return rt.convertErr(err)
	}
	n, err := r.NewStr(name)
	if err != nil {
		return rt.convertErr(err)
	}
	_, err = r.Call(fn, []pyrt.Value{n, pyrt.Bool(true)}, nil, nil)
	return rt.convertErr(err)
}

// Import imports module name, as importlib.import_module does.
func (rt *Runtime) Import(name string) (Value, error) {
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	m, err := rt.r.Import(name)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(m), nil
}

// Get is the global name of __main__.
func (rt *Runtime) Get(name string) (Value, error) {
	outer, err := rt.enter()
	if err != nil {
		return Value{}, err
	}
	defer rt.leave(outer)
	main, err := rt.r.Main()
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	v, err := rt.r.GetAttr(main, name)
	if err != nil {
		return Value{}, rt.convertErr(err)
	}
	return rt.wrap(v), nil
}

// Set binds the global name of __main__ to v, converted as ToValue does.
func (rt *Runtime) Set(name string, v any) error {
	outer, err := rt.enter()
	if err != nil {
		return err
	}
	defer rt.leave(outer)
	pv, err := rt.toPy(v)
	if err != nil {
		return err
	}
	main, err := rt.r.Main()
	if err != nil {
		return rt.convertErr(err)
	}
	return rt.convertErr(rt.r.SetAttr(main, name, pv))
}

// Interrupt stops the running program at its next call or back edge, from any goroutine; the call
// running returns ErrInterrupted. A request made while no call runs is dropped.
func (rt *Runtime) Interrupt() { rt.r.Interrupt() }

// Signal delivers signal sig to the program from any goroutine: its Python handler runs in the
// main thread at the next safe point (SIGINT raises KeyboardInterrupt by default).
func (rt *Runtime) Signal(sig int) { rt.r.Signal(sig) }

// Exception is a Python exception a call into the runtime ended with.
type Exception struct {
	// Type is the exception's type name, Message its str().
	Type, Message string
	// Traceback is the report CPython prints for it.
	Traceback string
	// Value is the exception object.
	Value Value
}

func (e *Exception) Error() string {
	if e.Message == "" {
		return e.Type
	}
	return e.Type + ": " + e.Message
}

// Exit is the SystemExit a call into the runtime ended with.
type Exit struct {
	Code    int
	Message string
}

func (e *Exit) Error() string { return fmt.Sprintf("python: exit status %d", e.Code) }

// convertErr turns a runtime error into the facade's: *Exit, *Exception, or the error itself.
func (rt *Runtime) convertErr(err error) error {
	if err == nil {
		return nil
	}
	exc, typ, report, ok := rt.r.Exception(err)
	if !ok || typ == "SystemExit" {
		if code, msg, isExit := rt.r.ExitCode(err); isExit {
			return &Exit{Code: code, Message: msg}
		}
		return err
	}
	e := &Exception{Type: typ, Traceback: report}
	if exc != (pyrt.Value{}) {
		e.Value = rt.wrap(exc)
		if s, serr := rt.r.Str(exc); serr == nil {
			e.Message = s
		}
	}
	return e
}

// wrap holds v for Go: pinned until Go drops the Value, unless it is all in its two words.
func (rt *Runtime) wrap(v pyrt.Value) Value {
	if pyrt.Immediate(v) {
		return Value{rt: rt, v: v}
	}
	return rt.wrapPinned(v)
}

// wrapPinned is wrap of a value that is not immediate: it holds v's object until the Value is
// dropped.
func (rt *Runtime) wrapPinned(v pyrt.Value) Value {
	slot := rt.r.Pin(v)
	p := &pin{slot: slot}
	runtime.AddCleanup(p, rt.unpin, slot)
	return Value{rt: rt, v: v, p: p}
}

// pin is a Value's hold on its object, let go by its cleanup. The pointer keeps it out of the
// allocator's batches of tiny pointer-free objects: a batch's cleanups wait on all of its objects,
// so a pin batched with one that stays reachable would keep its object forever.
type pin struct {
	slot int
	_    *byte
}

func (d *deadPins) add(slot int) {
	d.mu.Lock()
	d.slots = append(d.slots, slot)
	d.any.Store(true)
	d.mu.Unlock()
}

// sweep unpins the values Go dropped; it runs on entry, with the GIL held.
func (rt *Runtime) sweep() {
	if rt.dead.any.Load() {
		rt.sweepDead()
	}
}

func (rt *Runtime) sweepDead() {
	d := rt.dead
	d.mu.Lock()
	dead := d.slots
	d.slots = nil
	d.any.Store(false)
	d.mu.Unlock()
	for _, slot := range dead {
		rt.r.Unpin(slot)
	}
}
