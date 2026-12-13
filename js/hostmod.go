package js

// Host modules in JavaScript (docs/58 §3): each interface a hostmod registry provides is an ES module
// (and, through nodejs/require, a CommonJS one), and values cross in jco's default binding profile,
// as jco 1.41.0's generated bindings convert them for a JS caller of a component export.

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/samyfodil/warp/hostmod"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/wazy/component"
	"github.com/samyfodil/wazy/component/wit"
)

// hostmodHelperSource builds what the binding keeps on the JS side: ComponentError, the resource
// classes (a wrapper's rep is a private field, so no script can forge or read one), and the
// constructors it needs, taken before any script can replace them.
const hostmodHelperSource = `(function () {
  "use strict";
  const { Map: M, WeakRef: WR, FinalizationRegistry: FR, Error: E, TypeError: TE, Object: O } = globalThis;
  const dispose = Symbol.dispose;
  const typed = { u8: Uint8Array, s8: Int8Array, u16: Uint16Array, s16: Int16Array, u32: Uint32Array,
    s32: Int32Array, u64: BigUint64Array, s64: BigInt64Array, f32: Float32Array, f64: Float64Array };
  const entries = M.prototype.entries;
  class ComponentError extends E {
    constructor(value) {
      const enumerable = typeof value !== "string";
      super(enumerable ? String(value) + " (see error.payload)" : value);
      O.defineProperty(this, "payload", { value, enumerable });
    }
  }
  return {
    componentError: (v) => new ComponentError(v),
    typed: (k, buf) => new typed[k](buf),
    isMap: (v) => v instanceof M,
    newMap: (pairs) => new M(pairs),
    mapEntries: (m) => [...entries.call(m)],
    resource(name, ctor, drop, lent) {
      const live = new M();
      const reg = new FR((rep) => {
        const w = live.get(rep);
        if (w !== undefined && w.deref() !== undefined) return;
        live.delete(rep);
        drop(rep);
      });
      const track = (obj, rep) => {
        live.set(rep, new WR(obj));
        reg.register(obj, rep, obj);
        return obj;
      };
      const untrack = (obj, rep) => {
        reg.unregister(obj);
        const w = live.get(rep);
        if (w !== undefined && w.deref() === obj) live.delete(rep);
      };
      let minting, repOf;
      const C = class {
        #rep;
        constructor(...args) {
          if (minting !== undefined) {
            this.#rep = minting;
            return;
          }
          if (ctor === undefined) throw new E('"' + name + '" resource does not define a constructor');
          const rep = ctor(...args);
          this.#rep = rep;
          track(this, rep);
        }
        [dispose]() {
          const rep = typeof this === "object" && this !== null && #rep in this ? this.#rep : undefined;
          if (rep === undefined) return;
          if (lent(rep)) throw new TE("Resource error: " + name + " is lent to a pending call");
          this.#rep = undefined;
          untrack(this, rep);
          drop(rep);
        }
        static {
          repOf = (obj, move) => {
            const rep = typeof obj === "object" && obj !== null && #rep in obj ? obj.#rep : undefined;
            if (rep === undefined) throw new TE('Resource error: Not a valid "' + name + '" resource.');
            if (move) {
              untrack(obj, rep);
              obj.#rep = undefined;
            }
            return rep;
          };
        }
      };
      O.defineProperty(C, "name", { value: name });
      return {
        C,
        rep: repOf,
        wrap: (rep) => {
          const w = live.get(rep);
          const o = w === undefined ? undefined : w.deref();
          if (o !== undefined) return o;
          minting = rep;
          try {
            return track(new C(), rep);
          } finally {
            minting = undefined;
          }
        },
      };
    },
  };
})()`

// hostBinding is one Runtime's binding of a registry.
type hostBinding struct {
	r       *Runtime
	reg     *hostmod.Registry
	helper  Value
	classes map[uint32]*resClass           // by resource tag
	exports map[string]map[string]Value    // by interface
	calls   map[context.Context]*asyncCall // the AsyncFunc calls not settled yet
	wraps   int                            // own results liftResults has wrapped so far

	mu     sync.Mutex // closed and each call's res, which done reaches from any goroutine
	closed bool
}

// asyncCall is an AsyncFunc call not settled yet.
type asyncCall struct {
	h      *hostFn
	cancel context.CancelFunc
	res    []hostmod.Value // what done passed, until the call settles
}

type resClass struct {
	name           string
	tag            uint32
	cls, rep, wrap Value
	lends          map[uint32]int32 // by rep: how many calls borrow it, or ownLend
}

// ownLend marks a resource lent to a call as an own argument, which the call moves.
const ownLend = -1

// lend lends rep to a call, refusing one lent as an own already, or lent at all for an own.
func (rc *resClass) lend(rep uint32, own bool) bool {
	n := rc.lends[rep]
	switch {
	case own && n == 0:
		rc.lends[rep] = ownLend
	case !own && n >= 0:
		rc.lends[rep] = n + 1
	default:
		return false
	}
	return true
}

func (rc *resClass) unlend(rep uint32) {
	if n := rc.lends[rep]; n > 1 {
		rc.lends[rep] = n - 1
	} else {
		delete(rc.lends, rep)
	}
}

// lend is a resource argument lent to a call from the check of its argument: a borrow until the call
// returns, an own until it moves. v keeps the wrapper alive, so finalization cannot drop it meanwhile.
type lend struct {
	rc  *resClass
	rep uint32
	v   Value
	own bool
}

func unlendAll(ls []lend) {
	for _, l := range ls {
		l.rc.unlend(l.rep)
	}
}

// SetHostModules makes each interface reg provides an ES module of the Runtime, named as
// HostModuleSpecifiers names it, resolved ahead of the ModuleHost (DefineModule). It freezes reg. A
// Runtime takes one registry: setting the same one again does nothing, another is an error.
//
// Values cross as jco's default binding profile maps them (docs/58 §3): records are objects with
// lowerCamelCase fields, variants {tag, val}, enums their case names, flags objects of booleans,
// options the value or undefined, results {tag: "ok" | "err", val}, 64-bit integers BigInts, numeric
// lists typed arrays, maps Maps, tuples arrays, and resources instances of a class per resource. A
// function's own result returns its ok value and throws a ComponentError carrying the error value in
// .payload; a Go error from the implementation throws an Error.
func (r *Runtime) SetHostModules(reg *hostmod.Registry) error {
	if r.hostmods != nil {
		if r.hostmods.reg == reg {
			return nil
		}
		return errors.New("js: the Runtime already has another host module registry")
	}
	names, err := HostModuleSpecifiers(reg)
	if err != nil {
		return err
	}
	h, err := r.vm.EvalScriptNamed(jsruntime.InternalScriptName, hostmodHelperSource)
	if err != nil {
		return r.convertErr(err)
	}
	b := &hostBinding{r: r, reg: reg, classes: map[uint32]*resClass{}, exports: map[string]map[string]Value{},
		calls: map[context.Context]*asyncCall{}}
	if b.helper, err = r.wrap(h); err != nil {
		return err
	}
	r.hostmods = b
	for _, spec := range slices.Sorted(maps.Keys(names)) {
		if err := b.define(spec, names[spec]); err != nil {
			return err
		}
	}
	return nil
}

// HostModuleSpecifiers freezes reg and returns the module specifiers of the interfaces it provides:
// each one's qualified name ("acme:api/host@1.0.0") and, for an interface reg provides in one version
// only, its name without the version, the specifier jco's generated bindings import ("acme:api/host").
func HostModuleSpecifiers(reg *hostmod.Registry) (map[string]*hostmod.Interface, error) {
	ifaces, err := reg.Interfaces()
	if err != nil {
		return nil, err
	}
	out := map[string]*hostmod.Interface{}
	versions := map[string]int{}
	for _, in := range ifaces {
		out[in.Name] = in
		if base, _, ok := strings.Cut(in.Name, "@"); ok {
			versions[base]++
		}
	}
	for _, in := range ifaces {
		if base, _, ok := strings.Cut(in.Name, "@"); ok && versions[base] == 1 {
			out[base] = in
		}
	}
	return out, nil
}

// HostModuleExports returns the exports of the host module named iface (a HostModuleSpecifiers
// name), the values its ES module's namespace holds: what a CommonJS require of it returns.
func (r *Runtime) HostModuleExports(iface string) (map[string]Value, error) {
	if r.hostmods == nil {
		return nil, errors.New("js: the Runtime has no host modules")
	}
	d := r.synth[iface]
	if d == nil {
		return nil, fmt.Errorf("js: no host module %s", iface)
	}
	return d.mod.Evaluate()
}

func (b *hostBinding) define(specifier string, in *hostmod.Interface) error {
	var names []string
	for _, res := range in.Resources {
		names = append(names, upperCamel(res.Name))
	}
	for _, f := range in.Funcs {
		if f.WIT.Kind == wit.Freestanding {
			names = append(names, lowerCamel(f.Name))
		}
	}
	return b.r.DefineModule(specifier, SyntheticModule{
		Exports:  names,
		Evaluate: func() (map[string]Value, error) { return b.interfaceExports(in) },
	})
}

// interfaceExports builds an interface's exports once, so every name of the module (versioned or
// not, ES or CommonJS) shares the same functions and classes.
func (b *hostBinding) interfaceExports(in *hostmod.Interface) (map[string]Value, error) {
	if out, ok := b.exports[in.Name]; ok {
		return out, nil
	}
	out := map[string]Value{}
	for _, res := range in.Resources {
		rc, err := b.class(res.Tag)
		if err != nil {
			return nil, err
		}
		out[rc.name] = rc.cls
	}
	for _, f := range in.Funcs {
		if f.WIT.Kind != wit.Freestanding {
			continue
		}
		fn, err := b.function(f)
		if err != nil {
			return nil, err
		}
		out[lowerCamel(f.Name)] = fn
	}
	b.exports[in.Name] = out
	return out, nil
}

func (b *hostBinding) function(f *hostmod.Function) (Value, error) {
	if f.WIT.Accessor != wit.NotAccessor {
		return Value{}, fmt.Errorf("js: %s: accessor functions are not supported by the JS binding", f.Name)
	}
	if f.Impl == nil && f.AsyncImpl == nil {
		return Value{}, fmt.Errorf("js: %s is not implemented", f.Name)
	}
	hf := &hostFn{b: b, f: f, resolve: f.Sig.Types.Resolver()}
	name := lowerCamel(f.Name)
	if _, m, ok := strings.Cut(f.Name, "."); ok {
		name = lowerCamel(m)
	}
	if f.WIT.Kind == wit.Constructor {
		name = upperCamel(f.WIT.Resource)
	}
	if f.Sig.Desc.Async {
		return b.r.NewFunction(name, hf.callAsync)
	}
	return b.r.NewFunction(name, hf.call)
}

// class returns the resource class of tag, made on first use with its constructor, methods and
// static functions.
func (b *hostBinding) class(tag uint32) (*resClass, error) {
	if rc, ok := b.classes[tag]; ok {
		return rc, nil
	}
	res, in, err := b.reg.ResourceByTag(tag)
	if err != nil {
		return nil, err
	}
	r := b.r
	rc := &resClass{name: upperCamel(res.Name), tag: tag, lends: map[uint32]int32{}}
	lent, err := r.NewFunction("lent", func(c FunctionCall) (Value, error) {
		rep, _ := c.Argument(0).ToNumber()
		return r.ToValue(rc.lends[uint32(rep)] != 0)
	})
	if err != nil {
		return nil, err
	}
	drop, err := r.NewFunction("drop", func(c FunctionCall) (Value, error) {
		if res.Drop == nil {
			return Value{}, nil
		}
		rep, _ := c.Argument(0).ToNumber()
		return Value{}, res.Drop(b.ctx(), uint32(rep))
	})
	if err != nil {
		return nil, err
	}
	var ctor Value
	for _, f := range in.Funcs {
		if f.WIT.Resource == res.Name && f.WIT.Kind == wit.Constructor && f.Impl != nil {
			if ctor, err = b.function(f); err != nil {
				return nil, err
			}
		}
	}
	mk, err := b.helper.Get("resource")
	if err != nil {
		return nil, err
	}
	name, err := r.ToValue(rc.name)
	if err != nil {
		return nil, err
	}
	parts, err := r.Call(mk, b.helper, name, ctor, drop, lent)
	if err != nil {
		return nil, err
	}
	for k, dst := range map[string]*Value{"C": &rc.cls, "rep": &rc.rep, "wrap": &rc.wrap} {
		if *dst, err = parts.Get(k); err != nil {
			return nil, err
		}
	}
	b.classes[tag] = rc
	proto, err := rc.cls.Get("prototype")
	if err != nil {
		return nil, err
	}
	for _, f := range in.Funcs {
		if f.WIT.Resource != res.Name || f.Impl == nil && f.AsyncImpl == nil || (f.WIT.Kind != wit.Method && f.WIT.Kind != wit.Static) {
			continue
		}
		fn, err := b.function(f)
		if err != nil {
			return nil, err
		}
		_, m, _ := strings.Cut(f.Name, ".")
		target := rc.cls
		if f.WIT.Kind == wit.Method {
			target = proto
		}
		if err := target.Set(lowerCamel(m), fn); err != nil {
			return nil, err
		}
	}
	return rc, nil
}

func (b *hostBinding) ctx() context.Context {
	if b.r.ctx != nil {
		return b.r.ctx
	}
	return context.Background()
}

func (b *hostBinding) helperCall(name string, args ...Value) (Value, error) {
	fn, err := b.helper.Get(name)
	if err != nil {
		return Value{}, err
	}
	return b.r.Call(fn, b.helper, args...)
}

// hostFn calls one WIT function from JS.
type hostFn struct {
	b       *hostBinding
	f       *hostmod.Function
	resolve component.Resolver
}

func (h *hostFn) call(c FunctionCall) (Value, error) {
	args, borrows, err := h.args(c)
	if err != nil {
		return Value{}, err
	}
	defer unlendAll(borrows)
	ctx := h.b.ctx()
	res, err := h.f.Impl(ctx, args)
	if err != nil {
		return Value{}, err
	}
	return h.liftResults(ctx, res)
}

// args converts a call's arguments. Each resource is lent to the call as soon as its argument is
// checked, as converting the rest runs guest code, which then can neither dispose nor move it. The
// own arguments move once every argument converted, so a failed call leaves its wrappers usable; the
// borrows returned stay lent until the caller releases them.
func (h *hostFn) args(c FunctionCall) ([]hostmod.Value, []lend, error) {
	d := h.f.Sig.Desc
	args := make([]hostmod.Value, len(d.Params))
	var ls []lend
	for i, p := range d.Params {
		var v Value
		switch {
		case h.f.WIT.Kind == wit.Method && i == 0:
			v = c.This
		case h.f.WIT.Kind == wit.Method:
			v = c.Argument(i - 1)
		default:
			v = c.Argument(i)
		}
		x, err := h.lower(p.Type, v, &ls)
		if err != nil {
			unlendAll(ls)
			return nil, nil, err
		}
		args[i] = x
	}
	for i, l := range ls {
		if !l.own {
			continue
		}
		// A move that fails (on a builtin the guest replaced, or in the engine) keeps its rep in its
		// wrapper, but no call receives the reps moved before it.
		if _, err := h.rep(l.rc, l.v, true); err != nil {
			for _, m := range ls[:i] {
				if m.own {
					h.b.dropRep(h.b.ctx(), m.rc.tag, m.rep)
				}
			}
			unlendAll(ls)
			return nil, nil, err
		}
	}
	borrows := ls[:0]
	for _, l := range ls {
		if l.own {
			l.rc.unlend(l.rep)
		} else {
			borrows = append(borrows, l)
		}
	}
	clear(ls[len(borrows):])
	return args, borrows, nil
}

// callAsync is call for an async function, whose result is a promise. A Func runs to completion
// before it returns; an AsyncFunc settles the promise when it calls done, through Post.
func (h *hostFn) callAsync(c FunctionCall) (Value, error) {
	p, resolve, reject, err := h.b.r.NewPromise()
	if err != nil {
		return Value{}, err
	}
	if h.f.AsyncImpl == nil {
		v, err := h.call(c)
		return p, h.settle(resolve, reject, v, err)
	}
	args, borrows, err := h.args(c)
	if err != nil {
		return p, h.settle(resolve, reject, Value{}, err)
	}
	b := h.b
	ctx, cancel := context.WithCancel(b.ctx())
	call := &asyncCall{h: h, cancel: cancel}
	b.calls[ctx] = call
	var called atomic.Bool
	h.f.AsyncImpl(ctx, args, func(res []hostmod.Value, err error) {
		if called.Swap(true) {
			panic(fmt.Sprintf("hostmod: %s: done called twice", h.f.Name))
		}
		if err != nil {
			res = nil
		}
		b.mu.Lock()
		closed := b.closed
		if !closed {
			call.res = res
		}
		b.mu.Unlock()
		if closed {
			h.dropOwned(ctx, res, 0)
			return
		}
		b.r.post(func() error {
			if b.closed {
				return nil
			}
			delete(b.calls, ctx)
			cancel()
			unlendAll(borrows)
			var v Value
			if err == nil {
				v, err = h.liftResults(ctx, res)
			}
			return h.settle(resolve, reject, v, err)
		})
	})
	return p, nil
}

// settle resolves a call's promise with v, or rejects it with what err threw (an Error for a Go
// error). The error it returns is the engine's.
func (h *hostFn) settle(resolve, reject func(any) error, v Value, err error) error {
	var ex *Exception
	switch {
	case err == nil:
		err = resolve(v)
	case errors.As(err, &ex):
		err = reject(ex.Value())
	default:
		var e Value
		if e, err = h.b.r.NewGoError(err); err == nil {
			err = reject(e)
		}
	}
	return err
}

// PendingHostCalls returns how many calls to AsyncFunc host functions have not settled yet: an event
// loop stays alive while there are any.
func (r *Runtime) PendingHostCalls() int {
	if r.hostmods == nil {
		return 0
	}
	return len(r.hostmods.calls)
}

// close cancels the calls not settled yet, and drops the owned results of those done already.
func (b *hostBinding) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	for ctx, c := range b.calls {
		c.cancel()
		c.h.dropOwned(ctx, c.res, 0)
	}
}

// liftResults converts an implementation's results. When that fails halfway, the owned resources it
// did not reach are dropped, as no wrapper holds them.
func (h *hostFn) liftResults(ctx context.Context, res []hostmod.Value) (Value, error) {
	b := h.b
	saved := b.wraps
	b.wraps = 0
	v, err := h.liftAll(res)
	if err != nil {
		h.dropOwned(ctx, res, b.wraps)
	}
	b.wraps = saved
	return v, err
}

// dropOwned drops the owned resources in res past the first skip, in the order liftAll wraps them.
// It runs no JS.
func (h *hostFn) dropOwned(ctx context.Context, res []hostmod.Value, skip int) {
	var walk func(t component.TypeRef, x hostmod.Value)
	items := func(et component.TypeRef, x hostmod.Value) {
		if _, prim := h.desc(et).(component.PrimitiveDesc); prim {
			return
		}
		xs, _ := x.([]hostmod.Value)
		for _, it := range xs {
			walk(et, it)
		}
	}
	walk = func(t component.TypeRef, x hostmod.Value) {
		switch d := h.desc(t).(type) {
		case component.RecordDesc:
			if fields, ok := x.([]hostmod.Value); ok && len(fields) == len(d.Fields) {
				for i, fl := range d.Fields {
					walk(fl.Type, fields[i])
				}
			}
		case component.VariantDesc:
			if vv, ok := x.(hostmod.VariantValue); ok && int(vv.Disc) < len(d.Cases) && d.Cases[vv.Disc].Type != nil {
				walk(*d.Cases[vv.Disc].Type, vv.Payload)
			}
		case component.OptionDesc:
			if x != nil {
				walk(d.Element, x)
			}
		case component.ResultDesc:
			rv, ok := x.(hostmod.ResultValue)
			arm := d.Ok
			if rv.IsErr {
				arm = d.Err
			}
			if ok && arm != nil {
				walk(*arm, rv.Payload)
			}
		case component.TupleDesc:
			if elems, ok := x.([]hostmod.Value); ok && len(elems) == len(d.Elements) {
				for i, et := range d.Elements {
					walk(et, elems[i])
				}
			}
		case component.ListDesc:
			items(d.Element, x)
		case component.FixedListDesc:
			items(d.Element, x)
		case component.MapDesc:
			pairs, _ := x.([]hostmod.Value)
			for _, p := range pairs {
				if kv, ok := p.([]hostmod.Value); ok && len(kv) == 2 {
					walk(d.Key, kv[0])
					walk(d.Value, kv[1])
				}
			}
		case component.OwnDesc:
			rep, ok := x.(uint32)
			switch {
			case !ok:
			case skip > 0:
				skip--
			default:
				h.b.dropRep(ctx, d.ResourceType, rep)
			}
		}
	}
	d := h.f.Sig.Desc.Results
	if d.Unnamed != nil {
		if len(res) == 1 {
			walk(*d.Unnamed, res[0])
		}
		return
	}
	for i, nr := range d.Named {
		if i < len(res) {
			walk(nr.Type, res[i])
		}
	}
}

// dropRep drops rep, a resource of tag that no wrapper holds, with ctx's values but not its
// cancellation: a call cancelled or failed still releases what it was given.
func (b *hostBinding) dropRep(ctx context.Context, tag, rep uint32) {
	if res, _, err := b.reg.ResourceByTag(tag); err == nil && res.Drop != nil {
		res.Drop(context.WithoutCancel(ctx), rep)
	}
}

func (h *hostFn) liftAll(res []hostmod.Value) (Value, error) {
	r := h.b.r
	d := h.f.Sig.Desc.Results
	t := d.Unnamed
	if t == nil && len(d.Named) == 1 {
		t = &d.Named[0].Type
	}
	if t == nil && len(d.Named) > 1 {
		if len(res) != len(d.Named) {
			return Value{}, r.ThrowTypeError("%s returned %d results, want %d", h.f.Name, len(res), len(d.Named))
		}
		items := make([]Value, len(res))
		for i, nr := range d.Named {
			v, err := h.lift(nr.Type, res[i])
			if err != nil {
				return Value{}, err
			}
			items[i] = v
		}
		return r.NewArray(items...)
	}
	if t == nil {
		return Value{}, nil
	}
	if len(res) != 1 {
		return Value{}, r.ThrowTypeError("%s returned %d results, want 1", h.f.Name, len(res))
	}
	x := res[0]
	if rd, ok := h.desc(*t).(component.ResultDesc); ok {
		rv, ok := x.(hostmod.ResultValue)
		if !ok {
			return Value{}, h.wrongValue(x, "result")
		}
		if rv.IsErr {
			var payload Value
			if rd.Err != nil {
				var err error
				if payload, err = h.lift(*rd.Err, rv.Payload); err != nil {
					return Value{}, err
				}
			}
			e, err := h.b.helperCall("componentError", payload)
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.Throw(e)
		}
		if rd.Ok == nil {
			return Value{}, nil
		}
		t, x = rd.Ok, rv.Payload
	}
	if h.f.WIT.Kind == wit.Constructor {
		rep, ok := x.(uint32)
		if !ok {
			return Value{}, h.wrongValue(x, "own")
		}
		return r.ToValue(rep)
	}
	return h.lift(*t, x)
}

func (h *hostFn) desc(t component.TypeRef) component.TypeDesc {
	if t.Primitive != "" || t.TypeIndex == nil {
		return component.PrimitiveDesc{Prim: t.Primitive}
	}
	return h.resolve(*t.TypeIndex)
}

// typeName is t's WIT name, for messages.
func (h *hostFn) typeName(t component.TypeRef) string {
	if t.TypeIndex != nil {
		if n, ok := h.f.Sig.TypeNames[*t.TypeIndex]; ok {
			return n
		}
	}
	return fmt.Sprintf("%T", h.desc(t))
}

// nestedOption reports whether an option of t takes jco's tagged form: t is itself an option.
func (h *hostFn) nestedOption(t component.TypeRef) bool {
	_, ok := h.desc(t).(component.OptionDesc)
	return ok
}

func (h *hostFn) wrongValue(x hostmod.Value, want string) error {
	return h.b.r.ThrowTypeError("%s returned %T where the WIT type is %s", h.f.Name, x, want)
}

// ── JS to canonical (lowering) ──────────────────────────────────────────────────────────────────

func (h *hostFn) lower(t component.TypeRef, v Value, ls *[]lend) (hostmod.Value, error) {
	r := h.b.r
	switch d := h.desc(t).(type) {
	case component.PrimitiveDesc:
		return h.lowerPrim(d.Prim, v)
	case component.RecordDesc:
		if v.IsNullish() {
			return nil, r.ThrowTypeError("cannot convert %s to the record %s", v.String(), h.typeName(t))
		}
		out := make([]hostmod.Value, len(d.Fields))
		for i, fl := range d.Fields {
			fv, err := v.Get(lowerCamel(fl.Name))
			if err != nil {
				return nil, err
			}
			if out[i], err = h.lower(fl.Type, fv, ls); err != nil {
				return nil, err
			}
		}
		return out, nil
	case component.VariantDesc:
		tag, err := h.tagOf(v)
		if err != nil {
			return nil, err
		}
		for i, c := range d.Cases {
			if !tag.IsString() || tag.String() != c.Name {
				continue
			}
			var payload hostmod.Value
			if c.Type != nil {
				val, err := v.Get("val")
				if err != nil {
					return nil, err
				}
				if payload, err = h.lower(*c.Type, val, ls); err != nil {
					return nil, err
				}
			}
			return hostmod.VariantValue{Disc: uint32(i), Payload: payload}, nil
		}
		return nil, r.ThrowTypeError("invalid variant tag value `%s` (received `%s`) specified for `%s`", tag.String(), v.String(), upperCamel(h.typeName(t)))
	case component.EnumDesc:
		if v.IsString() {
			for i, c := range d.Cases {
				if v.String() == c {
					return uint32(i), nil
				}
			}
		}
		return nil, r.ThrowTypeError("%q is not one of the cases of %s", v.String(), h.typeName(t))
	case component.FlagsDesc:
		if v.IsNullish() {
			return uint32(0), nil
		}
		if !v.IsObject() || v.IsFunction() {
			return nil, r.ThrowTypeError("only an object, undefined or null can be converted to flags")
		}
		var bits uint32
		for i, n := range d.Names {
			fv, err := v.Get(lowerCamel(n))
			if err != nil {
				return nil, err
			}
			if fv.ToBoolean() {
				bits |= 1 << i
			}
		}
		return bits, nil
	case component.OptionDesc:
		if !h.nestedOption(d.Element) {
			if v.IsNullish() {
				return nil, nil
			}
			return h.lower(d.Element, v, ls)
		}
		tag, err := h.tagOf(v)
		if err != nil {
			return nil, err
		}
		switch {
		case tag.IsString() && tag.String() == "none":
			return nil, nil
		case tag.IsString() && tag.String() == "some":
			val, err := v.Get("val")
			if err != nil {
				return nil, err
			}
			return h.lower(d.Element, val, ls)
		}
		return nil, r.ThrowTypeError("invalid variant specified for option")
	case component.ResultDesc:
		tag, err := h.tagOf(v)
		if err != nil {
			return nil, err
		}
		arm, isErr := d.Ok, false
		switch {
		case tag.IsString() && tag.String() == "ok":
		case tag.IsString() && tag.String() == "err":
			arm, isErr = d.Err, true
		default:
			return nil, r.ThrowTypeError("invalid variant specified for result")
		}
		var payload hostmod.Value
		if arm != nil {
			val, err := v.Get("val")
			if err != nil {
				return nil, err
			}
			if payload, err = h.lower(*arm, val, ls); err != nil {
				return nil, err
			}
		}
		return hostmod.ResultValue{IsErr: isErr, Payload: payload}, nil
	case component.TupleDesc:
		if v.IsNullish() {
			return nil, r.ThrowTypeError("%s is not iterable", v.String())
		}
		items, err := r.Iterate(v)
		if err != nil {
			return nil, err
		}
		out := make([]hostmod.Value, len(d.Elements))
		for i, et := range d.Elements {
			var item Value
			if i < len(items) {
				item = items[i]
			}
			if out[i], err = h.lower(et, item, ls); err != nil {
				return nil, err
			}
		}
		return out, nil
	case component.ListDesc:
		return h.lowerList(d.Element, v, ls)
	case component.FixedListDesc:
		if v.IsNullish() {
			return nil, r.ThrowTypeError("cannot convert %s to a list of %d", v.String(), d.Length)
		}
		items := make([]Value, d.Length)
		for i := range items {
			var err error
			if items[i], err = v.Get(strconv.Itoa(i)); err != nil {
				return nil, err
			}
		}
		return h.lowerItems(d.Element, items, ls)
	case component.MapDesc:
		isMap, err := h.b.helperCall("isMap", v)
		if err != nil {
			return nil, err
		}
		if !isMap.ToBoolean() {
			return nil, r.ThrowTypeError("expected a Map")
		}
		ents, err := h.b.helperCall("mapEntries", v)
		if err != nil {
			return nil, err
		}
		pairs, err := r.Iterate(ents)
		if err != nil {
			return nil, err
		}
		out := make([]hostmod.Value, len(pairs))
		for i, p := range pairs {
			k, err := p.Get("0")
			if err != nil {
				return nil, err
			}
			val, err := p.Get("1")
			if err != nil {
				return nil, err
			}
			lk, err := h.lower(d.Key, k, ls)
			if err != nil {
				return nil, err
			}
			lv, err := h.lower(d.Value, val, ls)
			if err != nil {
				return nil, err
			}
			out[i] = []hostmod.Value{lk, lv}
		}
		return out, nil
	case component.OwnDesc:
		rc, err := h.b.class(d.ResourceType)
		if err != nil {
			return nil, err
		}
		return h.lendRep(rc, v, true, ls)
	case component.BorrowDesc:
		rc, err := h.b.class(d.ResourceType)
		if err != nil {
			return nil, err
		}
		return h.lendRep(rc, v, false, ls)
	default:
		return nil, r.ThrowTypeError("%s: the JS binding does not support %T yet", h.f.Name, d)
	}
}

// lendRep reads the rep of v, a resource of rc, and lends it to the call.
func (h *hostFn) lendRep(rc *resClass, v Value, own bool, ls *[]lend) (hostmod.Value, error) {
	rep, err := h.rep(rc, v, false)
	if err != nil {
		return nil, err
	}
	if !rc.lend(rep, own) {
		return nil, h.b.r.ThrowTypeError("Resource error: %s is lent to a pending call", rc.name)
	}
	*ls = append(*ls, lend{rc: rc, rep: rep, v: v, own: own})
	return rep, nil
}

func (h *hostFn) rep(rc *resClass, v Value, move bool) (uint32, error) {
	r := h.b.r
	mv, err := r.ToValue(move)
	if err != nil {
		return 0, err
	}
	rep, err := r.Call(rc.rep, Value{}, v, mv)
	if err != nil {
		return 0, err
	}
	n, err := rep.ToNumber()
	return uint32(n), err
}

// tagOf reads v.tag, a TypeError on undefined or null as the property read is.
func (h *hostFn) tagOf(v Value) (Value, error) {
	if v.IsNullish() {
		return Value{}, h.b.r.ThrowTypeError("Cannot read properties of %s (reading 'tag')", v.String())
	}
	return v.Get("tag")
}

func (h *hostFn) lowerPrim(p string, v Value) (hostmod.Value, error) {
	r := h.b.r
	switch p {
	case "bool":
		return v.ToBoolean(), nil
	case "s8", "u8", "s16", "u16", "s32", "u32":
		f, err := v.ToNumber()
		if err != nil {
			return nil, err
		}
		u := toUint32(f)
		switch p {
		case "s8":
			return int32(int8(u)), nil
		case "u8":
			return u & 0xff, nil
		case "s16":
			return int32(int16(u)), nil
		case "u16":
			return u & 0xffff, nil
		case "s32":
			return int32(u), nil
		}
		return u, nil
	case "s64", "u64":
		r := h.b.r
		raw, err := r.raw(v)
		if err != nil {
			return nil, err
		}
		bi, err := r.op(func() (value.Value, error) { return r.vm.BigIntOf(raw) })
		if err != nil {
			return nil, err
		}
		n := new(big.Int).And(bi.ToBigInt(), new(big.Int).SetUint64(math.MaxUint64)).Uint64()
		if p == "s64" {
			return int64(n), nil
		}
		return n, nil
	case "f32", "f64":
		f, err := v.ToNumber()
		if err != nil {
			return nil, err
		}
		if p == "f32" {
			return float32(f), nil
		}
		return f, nil
	case "char":
		if !v.IsString() {
			return nil, r.ThrowTypeError("must be a string")
		}
		s := wtf8.Canonicalize(v.String())
		c, n := wtf8.DecodeRuneInString(s)
		if s == "" || n != len(s) || !utf8.ValidRune(c) || (c == utf8.RuneError && n == 1) {
			return nil, r.ThrowTypeError("must be exactly one Unicode scalar value")
		}
		return c, nil
	case "string":
		if !v.IsString() {
			return nil, r.ThrowTypeError("expected a string, received [%s]", v.TypeOf())
		}
		return wellFormed(v.String()), nil
	}
	return nil, r.ThrowTypeError("%s: the JS binding does not support %s yet", h.f.Name, p)
}

// toUint32 is ECMAScript ToUint32 of a number.
func toUint32(f float64) uint32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return uint32(int64(math.Mod(math.Trunc(f), 1<<32)))
}

// wellFormed is the UTF-8 a TextEncoder makes of a JS string: each unpaired surrogate becomes U+FFFD.
func wellFormed(s string) string {
	s = wtf8.Canonicalize(s)
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		c, n := wtf8.DecodeRuneInString(s)
		if c >= 0xD800 && c <= 0xDFFF {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[:n])
		}
		s = s[n:]
	}
	return b.String()
}

// numericLists are the list elements jco maps to typed arrays, with their widths.
var numericLists = map[string]int{"u8": 1, "s8": 1, "u16": 2, "s16": 2, "u32": 4, "s32": 4, "u64": 8, "s64": 8, "f32": 4, "f64": 8}

func (h *hostFn) lowerList(et component.TypeRef, v Value, ls *[]lend) (hostmod.Value, error) {
	r := h.b.r
	if pd, ok := h.desc(et).(component.PrimitiveDesc); ok && numericLists[pd.Prim] != 0 && !v.IsArray() {
		buf, ok := r.Bytes(v)
		if !ok {
			return nil, r.ThrowTypeError("expected an array, a typed array or an ArrayBuffer, received [%s]", v.TypeOf())
		}
		return decodeNumeric(pd.Prim, buf), nil
	}
	if v.IsNullish() {
		return nil, r.ThrowTypeError("cannot convert %s to a list", v.String())
	}
	lv, err := v.Get("length")
	if err != nil {
		return nil, err
	}
	nf, err := lv.ToNumber()
	if err != nil {
		return nil, err
	}
	n := int(toLength(nf))
	if n > r.memBytes {
		return nil, h.rangeErr("list length %d exceeds the memory cap", n)
	}
	items := make([]Value, n)
	for i := range items {
		if items[i], err = v.Get(strconv.Itoa(i)); err != nil {
			return nil, err
		}
	}
	if pd, ok := h.desc(et).(component.PrimitiveDesc); ok && numericLists[pd.Prim] != 0 {
		for _, it := range items {
			if !h.validNumeric(pd.Prim, it) {
				return nil, r.ThrowTypeError("invalid %s value [%s]", pd.Prim, it.String())
			}
		}
	}
	return h.lowerItems(et, items, ls)
}

func toLength(f float64) float64 {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	return math.Min(math.Trunc(f), 1<<53-1)
}

func (h *hostFn) rangeErr(format string, args ...any) error {
	e, err := h.b.r.NewError("RangeError", fmt.Sprintf(format, args...))
	if err != nil {
		return err
	}
	return h.b.r.Throw(e)
}

// validNumeric is jco's _isValidNumericPrimitive, which an array element of a numeric list must pass.
func (h *hostFn) validNumeric(p string, v Value) bool {
	switch p {
	case "u64", "s64":
		if !v.IsBigInt() {
			return false
		}
		n := v.ToBigInt()
		if p == "u64" {
			return n.Sign() >= 0 && n.IsUint64()
		}
		return n.IsInt64()
	case "f32", "f64":
		return v.IsNumber()
	}
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	if f != math.Trunc(f) || math.IsInf(f, 0) {
		return false
	}
	lo, hi := intRange(p)
	return f >= float64(lo) && f <= float64(hi)
}

func intRange(p string) (int64, int64) {
	switch p {
	case "s8":
		return math.MinInt8, math.MaxInt8
	case "u8":
		return 0, math.MaxUint8
	case "s16":
		return math.MinInt16, math.MaxInt16
	case "u16":
		return 0, math.MaxUint16
	case "s32":
		return math.MinInt32, math.MaxInt32
	}
	return 0, math.MaxUint32
}

// lowerItems lowers list elements into the list's canonical shape: the Go slice of a fixed-width
// primitive element, a []Value otherwise.
func (h *hostFn) lowerItems(et component.TypeRef, items []Value, ls *[]lend) (hostmod.Value, error) {
	out := make([]hostmod.Value, len(items))
	for i, it := range items {
		var err error
		if out[i], err = h.lower(et, it, ls); err != nil {
			return nil, err
		}
	}
	pd, ok := h.desc(et).(component.PrimitiveDesc)
	if !ok {
		return out, nil
	}
	switch pd.Prim {
	case "bool":
		return typedSlice[bool](out), nil
	case "char":
		return typedSlice[rune](out), nil
	case "u8":
		s := make([]byte, len(out))
		for i, x := range out {
			s[i] = byte(x.(uint32))
		}
		return s, nil
	case "s8":
		s := make([]int8, len(out))
		for i, x := range out {
			s[i] = int8(x.(int32))
		}
		return s, nil
	case "u16":
		s := make([]uint16, len(out))
		for i, x := range out {
			s[i] = uint16(x.(uint32))
		}
		return s, nil
	case "s16":
		s := make([]int16, len(out))
		for i, x := range out {
			s[i] = int16(x.(int32))
		}
		return s, nil
	case "u32":
		return typedSlice[uint32](out), nil
	case "s32":
		return typedSlice[int32](out), nil
	case "u64":
		return typedSlice[uint64](out), nil
	case "s64":
		return typedSlice[int64](out), nil
	case "f32":
		return typedSlice[float32](out), nil
	case "f64":
		return typedSlice[float64](out), nil
	}
	return out, nil
}

func typedSlice[T any](xs []hostmod.Value) []T {
	s := make([]T, len(xs))
	for i, x := range xs {
		s[i] = x.(T)
	}
	return s
}

// decodeNumeric copies the bytes of a typed array or ArrayBuffer as a list of p, as jco copies them.
func decodeNumeric(p string, buf []byte) hostmod.Value {
	le := binary.LittleEndian
	w := numericLists[p]
	n := len(buf) / w
	switch p {
	case "u8":
		return append([]byte(nil), buf...)
	case "s8":
		s := make([]int8, n)
		for i := range s {
			s[i] = int8(buf[i])
		}
		return s
	case "u16", "s16":
		u := make([]uint16, n)
		for i := range u {
			u[i] = le.Uint16(buf[2*i:])
		}
		if p == "u16" {
			return u
		}
		s := make([]int16, n)
		for i, x := range u {
			s[i] = int16(x)
		}
		return s
	case "u32", "s32", "f32":
		u := make([]uint32, n)
		for i := range u {
			u[i] = le.Uint32(buf[4*i:])
		}
		switch p {
		case "s32":
			s := make([]int32, n)
			for i, x := range u {
				s[i] = int32(x)
			}
			return s
		case "f32":
			s := make([]float32, n)
			for i, x := range u {
				s[i] = math.Float32frombits(x)
			}
			return s
		}
		return u
	}
	u := make([]uint64, n)
	for i := range u {
		u[i] = le.Uint64(buf[8*i:])
	}
	switch p {
	case "s64":
		s := make([]int64, n)
		for i, x := range u {
			s[i] = int64(x)
		}
		return s
	case "f64":
		s := make([]float64, n)
		for i, x := range u {
			s[i] = math.Float64frombits(x)
		}
		return s
	}
	return u
}

// ── canonical to JS (lifting) ───────────────────────────────────────────────────────────────────

func (h *hostFn) lift(t component.TypeRef, x hostmod.Value) (Value, error) {
	r := h.b.r
	switch d := h.desc(t).(type) {
	case component.PrimitiveDesc:
		return h.liftPrim(d.Prim, x)
	case component.RecordDesc:
		fields, ok := x.([]hostmod.Value)
		if !ok || len(fields) != len(d.Fields) {
			return Value{}, h.wrongValue(x, "record "+h.typeName(t))
		}
		o, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		for i, fl := range d.Fields {
			if err := h.defineLifted(o, lowerCamel(fl.Name), fl.Type, fields[i]); err != nil {
				return Value{}, err
			}
		}
		return o, nil
	case component.VariantDesc:
		vv, ok := x.(hostmod.VariantValue)
		if !ok || int(vv.Disc) >= len(d.Cases) {
			return Value{}, h.wrongValue(x, "variant "+h.typeName(t))
		}
		c := d.Cases[vv.Disc]
		return h.tagged(c.Name, c.Type, vv.Payload, c.Type != nil)
	case component.EnumDesc:
		i, ok := x.(uint32)
		if !ok || int(i) >= len(d.Cases) {
			return Value{}, h.wrongValue(x, "enum "+h.typeName(t))
		}
		return r.ToValue(d.Cases[i])
	case component.FlagsDesc:
		bits, ok := x.(uint32)
		if !ok {
			return Value{}, h.wrongValue(x, "flags "+h.typeName(t))
		}
		if len(d.Names) < 32 && bits>>len(d.Names) != 0 {
			return Value{}, r.ThrowTypeError("flags have extraneous bits set")
		}
		o, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		for i, n := range d.Names {
			if err := o.DefineDataProperty(lowerCamel(n), mustBool(r, bits&(1<<i) != 0), true, true, true); err != nil {
				return Value{}, err
			}
		}
		return o, nil
	case component.OptionDesc:
		if !h.nestedOption(d.Element) {
			if x == nil {
				return Value{}, nil
			}
			return h.lift(d.Element, x)
		}
		if x == nil {
			return h.tagged("none", nil, nil, false)
		}
		return h.tagged("some", &d.Element, x, true)
	case component.ResultDesc:
		rv, ok := x.(hostmod.ResultValue)
		if !ok {
			return Value{}, h.wrongValue(x, "result")
		}
		if rv.IsErr {
			return h.tagged("err", d.Err, rv.Payload, true)
		}
		return h.tagged("ok", d.Ok, rv.Payload, true)
	case component.TupleDesc:
		elems, ok := x.([]hostmod.Value)
		if !ok || len(elems) != len(d.Elements) {
			return Value{}, h.wrongValue(x, "tuple")
		}
		items := make([]Value, len(elems))
		for i, et := range d.Elements {
			var err error
			if items[i], err = h.lift(et, elems[i]); err != nil {
				return Value{}, err
			}
		}
		return r.NewArray(items...)
	case component.ListDesc:
		return h.liftList(d.Element, x, -1, true)
	case component.FixedListDesc:
		return h.liftList(d.Element, x, int(d.Length), false)
	case component.MapDesc:
		pairs, ok := x.([]hostmod.Value)
		if !ok {
			return Value{}, h.wrongValue(x, "map")
		}
		items := make([]Value, len(pairs))
		for i, p := range pairs {
			kv, ok := p.([]hostmod.Value)
			if !ok || len(kv) != 2 {
				return Value{}, h.wrongValue(p, "map entry")
			}
			k, err := h.lift(d.Key, kv[0])
			if err != nil {
				return Value{}, err
			}
			v, err := h.lift(d.Value, kv[1])
			if err != nil {
				return Value{}, err
			}
			if items[i], err = r.NewArray(k, v); err != nil {
				return Value{}, err
			}
		}
		arr, err := r.NewArray(items...)
		if err != nil {
			return Value{}, err
		}
		return h.b.helperCall("newMap", arr)
	case component.OwnDesc:
		rep, ok := x.(uint32)
		if !ok {
			return Value{}, h.wrongValue(x, "own")
		}
		rc, err := h.b.class(d.ResourceType)
		if err != nil {
			return Value{}, err
		}
		n, err := r.ToValue(rep)
		if err != nil {
			return Value{}, err
		}
		w, err := r.Call(rc.wrap, Value{}, n)
		if err == nil {
			h.b.wraps++
		}
		return w, err
	default:
		return Value{}, r.ThrowTypeError("%s: the JS binding does not support %T yet", h.f.Name, d)
	}
}

func mustBool(r *Runtime, b bool) Value {
	v, _ := r.ToValue(b)
	return v
}

// tagged is jco's {tag, val} object; val is absent for a variant case without payload, undefined for
// a result arm without one.
func (h *hostFn) tagged(tag string, t *component.TypeRef, x hostmod.Value, withVal bool) (Value, error) {
	r := h.b.r
	o, err := r.NewObject()
	if err != nil {
		return Value{}, err
	}
	tv, err := r.ToValue(tag)
	if err != nil {
		return Value{}, err
	}
	if err := o.DefineDataProperty("tag", tv, true, true, true); err != nil {
		return Value{}, err
	}
	if !withVal {
		return o, nil
	}
	if t == nil {
		return o, o.DefineDataProperty("val", Value{}, true, true, true)
	}
	return o, h.defineLifted(o, "val", *t, x)
}

func (h *hostFn) defineLifted(o Value, key string, t component.TypeRef, x hostmod.Value) error {
	v, err := h.lift(t, x)
	if err != nil {
		return err
	}
	return o.DefineDataProperty(key, v, true, true, true)
}

func (h *hostFn) liftPrim(p string, x hostmod.Value) (Value, error) {
	r := h.b.r
	switch p {
	case "bool":
		if b, ok := x.(bool); ok {
			return r.ToValue(b)
		}
	case "s8", "u8", "s16", "u16", "s32", "u32":
		n, ok := goInt(x)
		if !ok {
			break
		}
		lo, hi := intRange(p)
		if n.Cmp(big.NewInt(lo)) < 0 || n.Cmp(big.NewInt(hi)) > 0 {
			return Value{}, r.ThrowTypeError("must be between %d and %d", lo, hi)
		}
		return r.ToValue(n.Int64())
	case "s64", "u64":
		n, ok := goInt(x)
		if !ok {
			break
		}
		if (p == "s64" && !n.IsInt64()) || (p == "u64" && (n.Sign() < 0 || !n.IsUint64())) {
			return Value{}, r.ThrowTypeError("%s out of range for %s", n, p)
		}
		return r.NewBigInt(n)
	case "f32":
		switch f := x.(type) {
		case float32:
			return r.ToValue(float64(f))
		case float64:
			return r.ToValue(float64(float32(f)))
		}
	case "f64":
		switch f := x.(type) {
		case float32:
			return r.ToValue(float64(f))
		case float64:
			return r.ToValue(f)
		}
	case "char":
		if c, ok := x.(rune); ok {
			if !utf8.ValidRune(c) {
				return Value{}, r.ThrowTypeError("not a valid char")
			}
			return r.ToValue(string(c))
		}
	case "string":
		if s, ok := x.(string); ok {
			if !utf8.ValidString(s) {
				return Value{}, r.ThrowTypeError("%s returned a string that is not valid UTF-8", h.f.Name)
			}
			return r.ToValue(s)
		}
	}
	return Value{}, h.wrongValue(x, p)
}

// goInt reads any Go integer.
func goInt(x hostmod.Value) (*big.Int, bool) {
	switch n := x.(type) {
	case int:
		return big.NewInt(int64(n)), true
	case int8:
		return big.NewInt(int64(n)), true
	case int16:
		return big.NewInt(int64(n)), true
	case int32:
		return big.NewInt(int64(n)), true
	case int64:
		return big.NewInt(n), true
	case uint:
		return new(big.Int).SetUint64(uint64(n)), true
	case uint8:
		return big.NewInt(int64(n)), true
	case uint16:
		return big.NewInt(int64(n)), true
	case uint32:
		return big.NewInt(int64(n)), true
	case uint64:
		return new(big.Int).SetUint64(n), true
	}
	return nil, false
}

// liftList makes a numeric list a typed array (a fixed-length list, as jco does, an array) and any
// other list an array. n is the fixed length, or -1.
func (h *hostFn) liftList(et component.TypeRef, x hostmod.Value, n int, typed bool) (Value, error) {
	r := h.b.r
	items, err := listItems(x)
	if err != nil {
		return Value{}, h.wrongValue(x, "list")
	}
	if n >= 0 && len(items) != n {
		return Value{}, r.ThrowTypeError("%s returned a list of %d where the WIT type has %d", h.f.Name, len(items), n)
	}
	pd, isPrim := h.desc(et).(component.PrimitiveDesc)
	w := numericLists[pd.Prim]
	if typed && isPrim && w != 0 {
		if len(items)*w > r.memBytes {
			return Value{}, h.rangeErr("list length %d exceeds the memory cap", len(items))
		}
		buf, err := encodeNumeric(pd.Prim, items)
		if err != nil {
			return Value{}, h.wrongValue(x, "list<"+pd.Prim+">")
		}
		ab, err := r.NewArrayBuffer(buf)
		if err != nil {
			return Value{}, err
		}
		k, err := r.ToValue(pd.Prim)
		if err != nil {
			return Value{}, err
		}
		return h.b.helperCall("typed", k, ab)
	}
	vals := make([]Value, len(items))
	for i, it := range items {
		if vals[i], err = h.lift(et, it); err != nil {
			return Value{}, err
		}
	}
	return r.NewArray(vals...)
}

// listItems reads a list in either canonical shape as one Value per element.
func listItems(x hostmod.Value) ([]hostmod.Value, error) {
	switch s := x.(type) {
	case []hostmod.Value:
		return s, nil
	case []byte:
		return anySlice(s), nil
	case []int8:
		return anySlice(s), nil
	case []uint16:
		return anySlice(s), nil
	case []int16:
		return anySlice(s), nil
	case []uint32:
		return anySlice(s), nil
	case []int32:
		return anySlice(s), nil
	case []uint64:
		return anySlice(s), nil
	case []int64:
		return anySlice(s), nil
	case []float32:
		return anySlice(s), nil
	case []float64:
		return anySlice(s), nil
	case []bool:
		return anySlice(s), nil
	}
	return nil, errors.New("not a list")
}

func anySlice[T any](s []T) []hostmod.Value {
	out := make([]hostmod.Value, len(s))
	for i, x := range s {
		out[i] = x
	}
	return out
}

// encodeNumeric is the little-endian bytes of a numeric list, each element range-checked.
func encodeNumeric(p string, items []hostmod.Value) ([]byte, error) {
	le := binary.LittleEndian
	w := numericLists[p]
	buf := make([]byte, len(items)*w)
	for i, it := range items {
		b := buf[i*w:]
		switch p {
		case "f32", "f64":
			var f float64
			switch v := it.(type) {
			case float32:
				f = float64(v)
			case float64:
				f = v
			default:
				return nil, errors.New("not a float")
			}
			if p == "f32" {
				le.PutUint32(b, math.Float32bits(float32(f)))
			} else {
				le.PutUint64(b, math.Float64bits(f))
			}
			continue
		}
		n, ok := goInt(it)
		if !ok {
			return nil, errors.New("not an integer")
		}
		switch p {
		case "u64":
			if n.Sign() < 0 || !n.IsUint64() {
				return nil, errors.New("out of range")
			}
			le.PutUint64(b, n.Uint64())
			continue
		case "s64":
			if !n.IsInt64() {
				return nil, errors.New("out of range")
			}
			le.PutUint64(b, uint64(n.Int64()))
			continue
		}
		lo, hi := intRange(p)
		if !n.IsInt64() || n.Int64() < lo || n.Int64() > hi {
			return nil, errors.New("out of range")
		}
		u := uint64(n.Int64())
		switch w {
		case 1:
			b[0] = byte(u)
		case 2:
			le.PutUint16(b, uint16(u))
		default:
			le.PutUint32(b, uint32(u))
		}
	}
	return buf, nil
}

// lowerCamel and upperCamel are jco's names for a WIT identifier (heck's casing of its
// hyphen-separated words).
func lowerCamel(s string) string { return camel(s, false) }
func upperCamel(s string) string { return camel(s, true) }

func camel(s string, upper bool) string {
	var b strings.Builder
	for i, w := range strings.Split(s, "-") {
		if w == "" {
			continue
		}
		w = strings.ToLower(w)
		if i > 0 || upper {
			w = strings.ToUpper(w[:1]) + w[1:]
		}
		b.WriteString(w)
	}
	return b.String()
}
