package runtime

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The rest of sys (docs/56 §7.64): breakpoint() and its hook, sys.unraisablehook, the recursion
// limit, the int/str conversion limit, getsizeof, stdlib_module_names, thread_info, the
// coroutine origin tracking depth, _getframemodulename, _current_frames and _current_exceptions,
// is_finalizing, call_tracing, the dlopen flags and the perf trampoline functions of a build without
// one. getrefcount and the allocator statistics are CPython's reference counting and allocator,
// which warp does not have; like PyPy, it leaves them out.

const defaultRecursionLimit = 1000

// cRecursionLimit is CPython 3.12's C_RECURSION_LIMIT for a release build: 3000 on Windows, 10000
// elsewhere.
func (r *Runtime) cRecursionLimit() int {
	if r.platform() == "windows" {
		return 3000
	}
	return 10000
}

// enterC is _Py_EnterRecursiveCall(where): one level more of a recursion CPython counts against the
// C recursion limit, refused past it; leaveC undoes it.
func (r *Runtime) enterC(where string) error {
	if r.cur.cDepth >= r.cRecursionLimit() {
		return raise("RecursionError", "maximum recursion depth exceeded%s", where)
	}
	r.cur.cDepth++
	return nil
}

func (r *Runtime) leaveC() { r.cur.cDepth-- }

func (r *Runtime) recursionLimit() int {
	if r.recLimit == 0 {
		return defaultRecursionLimit
	}
	return r.recLimit
}

// maxStrDigits is sys.get_int_max_str_digits(): 0 for no limit.
func (r *Runtime) maxStrDigits() int {
	if r.strDigitsSet {
		return r.strDigits
	}
	if n := r.opts.Config.Flags.IntMaxStrDigits; n != 0 {
		return n
	}
	return defaultMaxStrDigits
}

// checkStrDigits raises the ValueError int(str) gives for more decimal digits than the limit.
func (r *Runtime) checkStrDigits(digits int) error {
	if lim := r.maxStrDigits(); lim > 0 && digits > lim {
		return raise("ValueError", "Exceeds the limit (%d digits) for integer string conversion: value has %d digits; use sys.set_int_max_str_digits() to increase the limit", lim, digits)
	}
	return nil
}

// bigDecimal is str(b) under the conversion limit, as long_to_decimal_string checks it: an estimate
// from b's size in 30-bit digits refuses a hopeless conversion before doing it, using
// 10/3 >= log2(10), and the exact length decides the rest.
func (r *Runtime) bigDecimal(b *big.Int) (string, error) {
	lim := r.maxStrDigits()
	if size := (b.BitLen() + 29) / 30; lim > 0 && size >= 10*maxStrDigitsThreshold/(3*30)+2 && lim/(3*30) <= (size-11)/10 {
		return "", raise("ValueError", "Exceeds the limit (%d digits) for integer string conversion; use sys.set_int_max_str_digits() to increase the limit", lim)
	}
	s := b.String()
	if lim > 0 && len(strings.TrimPrefix(s, "-")) > lim {
		return "", raise("ValueError", "Exceeds the limit (%d digits) for integer string conversion; use sys.set_int_max_str_digits() to increase the limit", lim)
	}
	return s, nil
}

// intDigits validates body as long_from_string_base does, digits of base b with single underscores
// between them, and counts its digits, so the conversion limit is checked before any conversion.
func intDigits(body string, b int) (int, bool) {
	if body == "" || body[0] == '_' {
		return 0, false
	}
	digits, prev := 0, byte(0)
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '_':
			if prev == '_' {
				return 0, false
			}
		case digitValue(c) < b:
			digits++
		default:
			return 0, false
		}
		prev = c
	}
	return digits, prev != '_'
}

// digitValue is _PyLong_DigitValue: 0-35 for a digit or letter, 37 for anything else.
func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return 37
}

func lazyInit95() {
	// breakpoint(*args, **kws) calls sys.breakpointhook.
	def("breakpoint", 0, nil)
	setKw(globalBuiltins["breakpoint"], "breakpoint", nil, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		hook, err := r.sysStream("breakpointhook")
		if err != nil {
			return Value{}, err
		}
		if hook.Kind == model.KNone {
			return Value{}, raise("RuntimeError", "lost sys.breakpointhook")
		}
		var kwn []string
		var kwv []Value
		for k, v := range kw {
			kwn, kwv = append(kwn, k), append(kwv, v)
		}
		return r.callKw(hook, args, kwn, kwv)
	})
	bph := modKw("sys", "breakpointhook", nil, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		return r.breakpointHook(args, kw)
	})
	sysHookIDs["__breakpointhook__"] = bph
	uh := modFn("sys", "unraisablehook", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("unraisablehook", args, 1, 1); err != nil {
			return Value{}, err
		}
		return None, r.defaultUnraisable(args[0])
	})
	sysHookIDs["__unraisablehook__"] = uh
	modFn("sys", "getrecursionlimit", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getrecursionlimit", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(int64(r.recursionLimit())), nil
	})
	modFn("sys", "setrecursionlimit", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setrecursionlimit", args, 1, 1); err != nil {
			return Value{}, err
		}
		if args[0].Kind == model.KFloat {
			return Value{}, raise("TypeError", "'float' object cannot be interpreted as an integer")
		}
		v, err := r.indexValue(args[0])
		if err != nil {
			return Value{}, err
		}
		n, ok := r.int64Of(v)
		if !ok || n > 1<<31-1 {
			return Value{}, raise("OverflowError", "Python int too large to convert to C int")
		}
		if n < 1 {
			return Value{}, raise("ValueError", "recursion limit must be greater or equal than 1")
		}
		if depth := len(r.frames); int(n) <= depth {
			return Value{}, raise("RecursionError", "cannot set the recursion limit to %d at the recursion depth %d: the limit is too low", n, depth)
		}
		r.recLimit = int(n)
		return None, nil
	})
	modFn("sys", "get_int_max_str_digits", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_int_max_str_digits", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(int64(r.maxStrDigits())), nil
	})
	modKw("sys", "set_int_max_str_digits", []string{"maxdigits"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("set_int_max_str_digits", args, 0, 1); err != nil {
			return Value{}, err
		}
		v := kwOr(kw, args, 0, "maxdigits", Value{})
		if v.Kind == model.KUnbound {
			return Value{}, raise("TypeError", "set_int_max_str_digits() missing required argument 'maxdigits' (pos 1)")
		}
		iv, err := r.indexValue(v)
		if err != nil {
			return Value{}, err
		}
		n, _ := r.int64Of(iv)
		if n != 0 && n < maxStrDigitsThreshold {
			return Value{}, raise("ValueError", "maxdigits must be 0 or larger than %d", maxStrDigitsThreshold)
		}
		r.strDigits, r.strDigitsSet = int(n), true
		return None, nil
	})
	modFn("sys", "getsizeof", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getsizeof", args, 1, 2); err != nil {
			return Value{}, err
		}
		fn, err := r.getAttr(r.classOf(args[0]), "__sizeof__")
		if err != nil {
			if len(args) == 2 {
				return args[1], nil
			}
			return Value{}, raise("TypeError", "Type %s doesn't define __sizeof__", r.typeName(args[0]))
		}
		size, err := r.call(fn, []Value{args[0]})
		if err != nil {
			if len(args) == 2 && r.errIs(err, "TypeError") {
				return args[1], nil
			}
			return Value{}, err
		}
		n, err := r.indexValue(size)
		if err != nil {
			return Value{}, err
		}
		if b := r.bigOf(n); b.Sign() < 0 {
			return Value{}, raise("ValueError", "__sizeof__() should return >= 0")
		}
		if args[0].Kind == model.KDict && n.Kind == model.KInt {
			// The GC preheader of an exact dict, as sys.getsizeof adds it for a GC-tracked type.
			return Int(int64(n.Payload) + 16), nil
		}
		return n, nil
	})
	modFn("sys", "is_finalizing", func(r *Runtime, args []Value) (Value, error) { return Bool(r.finalizing), nil })
	modFn("sys", "call_tracing", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("call_tracing", args, 2, 2); err != nil {
			return Value{}, err
		}
		if args[1].Kind != model.KTuple {
			return Value{}, raise("TypeError", "call_tracing() argument 2 must be tuple, not %s", r.typeName(args[1]))
		}
		items, err := r.items(args[1])
		if err != nil {
			return Value{}, err
		}
		// _PyEval_CallTracing: the call is traced though a trace function makes it.
		saved := r.cur.tracing
		r.cur.tracing = 0
		defer func() { r.cur.tracing = saved }()
		return r.call(args[0], items)
	})
	modFn("sys", "_clear_type_cache", func(r *Runtime, args []Value) (Value, error) { return None, nil })
	modFn("sys", "get_coroutine_origin_tracking_depth", func(r *Runtime, args []Value) (Value, error) {
		return Int(int64(r.coroOriginDepth)), nil
	})
	modKw("sys", "set_coroutine_origin_tracking_depth", []string{"depth"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		v := kwOr(kw, args, 0, "depth", Value{})
		if v.Kind == model.KUnbound {
			return Value{}, raise("TypeError", "set_coroutine_origin_tracking_depth() missing required argument 'depth' (pos 1)")
		}
		n, err := r.clinicInt(v)
		if err != nil {
			return Value{}, err
		}
		if n < 0 {
			return Value{}, raise("ValueError", "depth must be >= 0")
		}
		r.coroOriginDepth = int(n)
		return None, nil
	})
	modKw("sys", "_getframemodulename", []string{"depth"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		depth := 0
		if v := kwOr(kw, args, 0, "depth", Value{}); v.Kind != model.KUnbound {
			var err error
			if depth, err = r.clinicInt(v); err != nil {
				return Value{}, err
			}
		}
		i := len(r.frames) - 1 - depth
		if depth < 0 || i < 0 {
			return None, nil
		}
		k, err := r.newStr("__name__")
		if err != nil {
			return Value{}, err
		}
		name, err := r.getItem(globalsValue(r.frames[i].globals), k)
		if err != nil {
			if r.errIs(err, "KeyError") {
				return None, nil
			}
			return Value{}, err
		}
		return name, nil
	})
	modFn("sys", "_current_frames", func(r *Runtime, args []Value) (Value, error) {
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		if len(r.frames) > 0 {
			f, err := r.liveFrame(len(r.frames) - 1)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSet(mem.Ref(d.Payload), Int(r.cur.ident), f); err != nil {
				return Value{}, err
			}
		}
		for _, t := range r.threads {
			if t == r.cur || len(t.frames) == 0 {
				continue
			}
			f, err := r.parkedFrame(t)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSet(mem.Ref(d.Payload), Int(t.ident), f); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	modFn("sys", "_current_exceptions", func(r *Runtime, args []Value) (Value, error) {
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		if exc := r.handledException(); exc.Kind != model.KNone {
			if err := r.dictSet(mem.Ref(d.Payload), Int(r.cur.ident), exc); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	modFn("sys", "getdlopenflags", func(r *Runtime, args []Value) (Value, error) {
		if !r.dlopenSet {
			return Int(2), nil // RTLD_NOW
		}
		return Int(int64(r.dlopenFlags)), nil
	})
	modFn("sys", "setdlopenflags", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("setdlopenflags", args, 1, 1); err != nil {
			return Value{}, err
		}
		n, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		r.dlopenFlags, r.dlopenSet = int(n), true
		return None, nil
	})
	modFn("sys", "activate_stack_trampoline", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("activate_stack_trampoline", args, 1, 1); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "activate_stack_trampoline() argument must be str, not %s", r.typeName(args[0]))
		}
		return Value{}, raise("ValueError", "perf trampoline not available")
	})
	modFn("sys", "deactivate_stack_trampoline", func(r *Runtime, args []Value) (Value, error) { return None, nil })
	modFn("sys", "is_stack_trampoline_active", func(r *Runtime, args []Value) (Value, error) { return Bool(false), nil })
}

// sysHookIDs are the builtins sys.__breakpointhook__ and sys.__unraisablehook__ keep, the hooks'
// originals.
var sysHookIDs = map[string]int{}

// breakpointHook is sys.breakpointhook's default: PYTHONBREAKPOINT names the callable ("0" none,
// unset or empty pdb.set_trace), imported and called with the arguments; an unimportable one warns.
func (r *Runtime) breakpointHook(args []Value, kw map[string]Value) (Value, error) {
	hook := ""
	if r.opts.Config.Flags.IgnoreEnvironment == 0 {
		for _, kv := range r.hostOS().Env.Environ() {
			if v, ok := strings.CutPrefix(kv, "PYTHONBREAKPOINT="); ok {
				hook = v
			}
		}
	}
	if hook == "0" {
		return None, nil
	}
	if hook == "" {
		hook = "pdb.set_trace"
	}
	mod, attr := "builtins", hook
	if i := strings.LastIndexByte(hook, '.'); i >= 0 {
		mod, attr = hook[:i], hook[i+1:]
	}
	target, err := func() (Value, error) {
		m, err := r.importModule(mod)
		if err != nil {
			return Value{}, err
		}
		return r.getAttr(m, attr)
	}()
	if err != nil {
		if r.errIs(err, "ImportError") || r.errIs(err, "AttributeError") {
			return None, r.warn("RuntimeWarning", "Ignoring unimportable $PYTHONBREAKPOINT: \""+hook+"\"")
		}
		return Value{}, err
	}
	var kwn []string
	var kwv []Value
	for k, v := range kw {
		kwn, kwv = append(kwn, k), append(kwv, v)
	}
	return r.callKw(target, args, kwn, kwv)
}

// unraisableArgs is the UnraisableHookArgs struct sequence for an error nothing can catch.
func (r *Runtime) unraisableArgs(obj Value, err error, msg string) (Value, error) {
	cls, cerr := r.structSeqType("builtins", "UnraisableHookArgs", []string{"exc_type", "exc_value", "exc_traceback", "err_msg", "object"})
	if cerr != nil {
		return Value{}, cerr
	}
	excType, excValue, tb := None, None, None
	if pe, ok := err.(*PyError); ok && len(pe.TB) == 0 && len(r.frames) > 0 &&
		(pe.Exc.Kind == 0 || pe.Exc.Kind == model.KExc && r.excField(mem.Ref(pe.Exc.Payload), excTracebackF).Kind == model.KNone) {
		// _PyErr_WriteUnraisableMsg: an exception without a traceback takes the running frame's.
		f := r.frames[len(r.frames)-1]
		r.traceHere(err, f.fi, f.pc)
	}
	if exc, ok := r.caught(err); ok {
		excType, excValue, tb = r.classOf(exc), exc, r.excField(mem.Ref(exc.Payload), excTracebackF)
	}
	m := None
	if msg != "" {
		var nerr error
		if m, nerr = r.newStr(msg); nerr != nil {
			return Value{}, nerr
		}
	}
	return r.newStructSeq(cls, []Value{excType, excValue, tb, m, obj})
}

// defaultUnraisable is sys.__unraisablehook__: "Exception ignored in: <object>" and the traceback,
// on sys.stderr.
func (r *Runtime) defaultUnraisable(arg Value) error {
	field := func(name string) Value {
		v, err := r.getAttr(arg, name)
		if err != nil {
			return None
		}
		return v
	}
	var sb strings.Builder
	msg, obj := field("err_msg"), field("object")
	switch {
	case msg.Kind == value.KindString:
		sb.WriteString(r.m.ReadString(mem.Ref(msg.Payload)))
		if obj.Kind != model.KNone {
			sb.WriteString(": ")
		} else {
			sb.WriteString(":")
		}
	case obj.Kind != model.KNone:
		sb.WriteString("Exception ignored in: ")
	}
	if obj.Kind != model.KNone {
		s, err := r.toRepr(obj)
		if err != nil {
			s = "<object repr() failed>"
		}
		sb.WriteString(s)
	}
	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	if exc := field("exc_value"); exc.Kind == model.KExc {
		sb.WriteString(r.FormatException(r.excError(exc)))
	}
	r.writeStderr(sb.String())
	return nil
}

// parkedFrame is the innermost frame of a thread that is not running, chained to its callers. A
// parked thread's registers live in its own stack cell, which the frame objects do not read: their
// f_locals is empty (docs/56 §7.64).
func (r *Runtime) parkedFrame(t *pyThread) (Value, error) {
	back := None
	for _, f := range t.frames {
		locals, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		if back, err = r.frameObject(f.fi, r.lineAt(f.fi, f.pc), f.pc, f.globals, f.builtins, locals, back); err != nil {
			return Value{}, err
		}
		r.hold(back)
	}
	return back, nil
}

func init() { lazyInits = append(lazyInits, lazyInit95) }
