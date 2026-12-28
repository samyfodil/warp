package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _contextvars is docs/56 §7.69, a port of CPython 3.12's Python/context.c. Each thread has its own
// current Context, empty until first use. A Context's mapping is a dict that is never changed once
// made: ContextVar.set replaces it with a copy, so an iteration or an earlier copy keeps its
// snapshot as CPython's HAMT gives it. Context, ContextVar and Token are native records
// (kinds ioContext, ioContextVar, ioToken), final classes as CPython's are.

// Record fields after the kind.
const (
	ctxVars = iota
	ctxEntered
	ctxPrev
)

const (
	cvName = iota
	cvDefault
)

const (
	tokCtx = iota
	tokVar
	tokOld
	tokUsed
)

func (r *Runtime) ctxClass(name string) Value { return r.hostClasses["_contextvars."+name] }

func (r *Runtime) ctxClasses() error {
	if _, ok := r.hostClasses["_contextvars.Context"]; ok {
		return nil
	}
	_, err := r.importModule("_contextvars")
	return err
}

func (r *Runtime) newContext(vars Value) (Value, error) {
	if err := r.ctxClasses(); err != nil {
		return Value{}, err
	}
	if vars.Kind == 0 {
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		vars = d
	}
	r.hold(vars)
	return r.ioNew(r.ctxClass("Context"), ioContext, vars, rawInt(0), None)
}

// lookupError is LookupError(var), whose message is its repr.
func (r *Runtime) lookupError(v Value) error {
	return &PyError{Type: "LookupError", Args: []Value{v}}
}

// tokenMissing is Token.MISSING, the old value of a token for a variable that had none.
func (r *Runtime) tokenMissing() (Value, error) {
	if m, ok := r.hostClasses["_contextvars.Token.MISSING"]; ok {
		return m, nil
	}
	// Its type is CPython's Token.MISSING: module "Token", name "MISSING".
	cls, err := r.goClass("Token", "MISSING", typeValue(tyObject), []member{{"__repr__", tokenMissingRepr}})
	if err != nil {
		return Value{}, err
	}
	r.hold(cls)
	m, err := r.newInstance(cls, None)
	if err != nil {
		return Value{}, err
	}
	r.forever(m)
	r.hostClasses["_contextvars.Token.MISSING"] = m
	return m, nil
}

var tokenMissingRepr = methodFn("__repr__", func(r *Runtime, args []Value) (Value, error) { return r.newStr("<Token.MISSING>") })

// currentContext is the calling thread's context.
func (r *Runtime) currentContext() (Value, error) {
	if r.cur.ctx.Kind == 0 {
		c, err := r.newContext(Value{})
		if err != nil {
			return Value{}, err
		}
		r.recount(r.cur.ctx, c)
		r.cur.ctx = c
		r.publishContext()
	}
	return r.cur.ctx, nil
}

// ctxState is the state of a method's receiver, args[0], of IO kind kind; a call with none raises
// as CPython's unbound method does.
func (r *Runtime) ctxState(args []Value, kind int, method string) (mem.Ref, error) {
	if len(args) == 0 {
		cls := map[int]string{ioContext: "Context", ioContextVar: "ContextVar", ioToken: "Token"}[kind]
		return 0, raise("TypeError", "unbound method %s.%s() needs an argument", cls, method)
	}
	return r.ioState(args[0], kind, method)
}

func (r *Runtime) ctxVarsOf(ctx Value) mem.Ref {
	st, _, _ := r.ioKind(ctx)
	return mem.Ref(r.ioField(st, ctxVars).Payload)
}

func (r *Runtime) isContextVar(v Value) bool {
	_, k, ok := r.ioKind(v)
	return ok && k == ioContextVar
}

// ctxKey is a Context method's key, which must be a ContextVar.
func (r *Runtime) ctxKey(v Value) error {
	if !r.isContextVar(v) {
		return raise("TypeError", "a ContextVar key was expected, got %s", r.repr(v))
	}
	return nil
}

// ctxSet replaces the current context's mapping with a copy where var is val (unbound: removed).
func (r *Runtime) ctxSet(var_, val Value) error {
	ctx, err := r.currentContext()
	if err != nil {
		return err
	}
	st, _, _ := r.ioKind(ctx)
	old := mem.Ref(r.ioField(st, ctxVars).Payload)
	fresh, err := r.newDict()
	if err != nil {
		return err
	}
	r.hold(fresh)
	keys, vals := r.dictRecords(old)
	for i, k := range keys {
		if k == var_ && val.Kind == 0 {
			continue
		}
		if err := r.dictSet(mem.Ref(fresh.Payload), k, vals[i]); err != nil {
			return err
		}
	}
	if val.Kind != 0 {
		if err := r.dictSet(mem.Ref(fresh.Payload), var_, val); err != nil {
			return err
		}
	}
	r.setField(st, 1+ctxVars, fresh)
	r.publishContext()
	return nil
}

func (r *Runtime) ctxVarGet(var_ Value) (Value, bool, error) {
	ctx, err := r.currentContext()
	if err != nil {
		return Value{}, false, err
	}
	return r.dictGet(r.ctxVarsOf(ctx), var_)
}

func (r *Runtime) contextVarRepr(v Value) (string, error) {
	st, _, _ := r.ioKind(v)
	name, err := r.toRepr(r.ioField(st, cvName))
	if err != nil {
		return "", err
	}
	s := "<ContextVar name=" + name
	if d := r.ioField(st, cvDefault); d.Kind != 0 {
		ds, err := r.toRepr(d)
		if err != nil {
			return "", err
		}
		s += " default=" + ds
	}
	return s + " at " + idHex(v) + ">", nil
}

func (r *Runtime) tokenRepr(v Value) (string, error) {
	st, _, _ := r.ioKind(v)
	s := "<Token"
	if r.ioInt(st, tokUsed) != 0 {
		s += " used"
	}
	vr, err := r.contextVarRepr(r.ioField(st, tokVar))
	if err != nil {
		return "", err
	}
	return s + " var=" + vr + " at " + idHex(v) + ">", nil
}

var ctxMembers, ctxVarMembers, tokenMembers []member
var tokenAttrs, ctxVarAttrs []nativeAttr

func lazyInit15() {
	method := func(kind int, name string, lo, hi int, fn func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error)) member {
		return member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ctxState(args, kind, name)
			if err != nil {
				return Value{}, err
			}
			if err := arity(name, args[1:], lo, hi); err != nil {
				return Value{}, err
			}
			return fn(r, st, args[0], args[1:])
		})}
	}
	view := func(name string, pick func(r *Runtime, k, v Value) (Value, error)) member {
		return method(ioContext, name, 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			keys, vals := r.dictRecords(mem.Ref(r.ioField(st, ctxVars).Payload))
			items := make([]Value, len(keys))
			for i := range keys {
				v, err := pick(r, keys[i], vals[i])
				if err != nil {
					return Value{}, err
				}
				r.hold(v)
				items[i] = v
			}
			return r.nativeIter(name, items)
		})
	}
	ctxMembers = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) > 1 || len(kwn) > 0 {
				return Value{}, raise("TypeError", "Context() does not accept any arguments")
			}
			return r.newContext(Value{})
		})},
		{"__hash__", -1},
		method(ioContext, "__getitem__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			if err := r.ctxKey(args[0]); err != nil {
				return Value{}, err
			}
			v, ok, err := r.dictGet(mem.Ref(r.ioField(st, ctxVars).Payload), args[0])
			if err == nil && !ok {
				err = r.keyError(args[0])
			}
			return v, err
		}),
		method(ioContext, "__contains__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			if err := r.ctxKey(args[0]); err != nil {
				return Value{}, err
			}
			_, ok, err := r.dictGet(mem.Ref(r.ioField(st, ctxVars).Payload), args[0])
			return Bool(ok), err
		}),
		method(ioContext, "__len__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return Int(int64(r.dictLen(mem.Ref(r.ioField(st, ctxVars).Payload)))), nil
		}),
		view("__iter__", func(r *Runtime, k, v Value) (Value, error) { return k, nil }),
		method(ioContext, "__eq__", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			ost, k, ok := r.ioKind(args[0])
			if !ok || k != ioContext {
				return Value{Kind: model.KNotImplemented, Payload: 0}, nil
			}
			eq, err := r.equal(r.ioField(st, ctxVars), r.ioField(ost, ctxVars))
			return Bool(eq), err
		}),
		method(ioContext, "get", 1, 2, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			if err := r.ctxKey(args[0]); err != nil {
				return Value{}, err
			}
			v, ok, err := r.dictGet(mem.Ref(r.ioField(st, ctxVars).Payload), args[0])
			if err != nil || ok {
				return v, err
			}
			if len(args) == 2 {
				return args[1], nil
			}
			return None, nil
		}),
		view("items", func(r *Runtime, k, v Value) (Value, error) { return r.newTuple([]Value{k, v}) }),
		view("keys", func(r *Runtime, k, v Value) (Value, error) { return k, nil }),
		view("values", func(r *Runtime, k, v Value) (Value, error) { return v, nil }),
		method(ioContext, "copy", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			return r.newContext(r.ioField(st, ctxVars))
		}),
		{"run", methodKw("run", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			st, err := r.ctxState(args, ioContext, "run")
			if err != nil {
				return Value{}, err
			}
			if len(args) < 2 {
				return Value{}, raise("TypeError", "run() missing 1 required positional argument")
			}
			if r.ioInt(st, ctxEntered) != 0 {
				return Value{}, raise("RuntimeError", "cannot enter context: %s is already entered", r.repr(args[0]))
			}
			prev, err := r.currentContext()
			if err != nil {
				return Value{}, err
			}
			r.setField(st, 1+ctxPrev, prev)
			r.ioSetInt(st, ctxEntered, 1)
			t := r.cur
			r.recount(t.ctx, args[0])
			t.ctx = args[0]
			r.publishContext()
			res, cerr := r.callKw(args[1], args[2:], kwn, kwv)
			r.recount(t.ctx, prev)
			t.ctx = prev
			r.publishContext()
			r.ioSetInt(st, ctxEntered, 0)
			r.setField(st, 1+ctxPrev, None)
			return res, cerr
		})},
	}

	ctxVarMembers = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) != 2 {
				return Value{}, raise("TypeError", "ContextVar() takes exactly 1 positional argument (%d given)", max(len(args)-1, 0))
			}
			def := Value{}
			for i, k := range kwn {
				if k != "default" {
					return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for ContextVar()", k)
				}
				def = kwv[i]
			}
			if r.unwrap(args[1]).Kind != value.KindString {
				return Value{}, raise("TypeError", "context variable name must be a str")
			}
			if err := r.ctxClasses(); err != nil {
				return Value{}, err
			}
			return r.ioNew(r.ctxClass("ContextVar"), ioContextVar, args[1], def)
		})},
		method(ioContextVar, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			s, err := r.contextVarRepr(self)
			if err != nil {
				return Value{}, err
			}
			return r.newStr(s)
		}),
		{"get", methodFn("get", func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ctxState(args, ioContextVar, "get")
			if err != nil {
				return Value{}, err
			}
			self, args := args[0], args[1:]
			if err := unpackTuple("get", args, 0, 1); err != nil {
				return Value{}, err
			}
			v, ok, err := r.ctxVarGet(self)
			if err != nil || ok {
				return v, err
			}
			if len(args) == 1 {
				return args[0], nil
			}
			if d := r.ioField(st, cvDefault); d.Kind != 0 {
				return d, nil
			}
			return Value{}, r.lookupError(self)
		})},
		{"set", methodFn("set", func(r *Runtime, args []Value) (Value, error) {
			if _, err := r.ctxState(args, ioContextVar, "set"); err != nil {
				return Value{}, err
			}
			if len(args) != 2 {
				return Value{}, raise("TypeError", "ContextVar.set() takes exactly one argument (%d given)", len(args)-1)
			}
			ctx, err := r.currentContext()
			if err != nil {
				return Value{}, err
			}
			old, ok, err := r.dictGet(r.ctxVarsOf(ctx), args[0])
			if err != nil {
				return Value{}, err
			}
			if !ok {
				old = Value{}
			}
			r.hold(old)
			if err := r.ctxSet(args[0], args[1]); err != nil {
				return Value{}, err
			}
			return r.ioNew(r.ctxClass("Token"), ioToken, ctx, args[0], old, rawInt(0))
		})},
		method(ioContextVar, "reset", 1, 1, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			tst, k, ok := r.ioKind(args[0])
			if !ok || k != ioToken {
				return Value{}, raise("TypeError", "expected an instance of Token, got %s", r.repr(args[0]))
			}
			if r.ioInt(tst, tokUsed) != 0 {
				s, _ := r.tokenRepr(args[0])
				return Value{}, raise("RuntimeError", "%s has already been used once", s)
			}
			if r.ioField(tst, tokVar) != self {
				s, _ := r.tokenRepr(args[0])
				return Value{}, raise("ValueError", "%s was created by a different ContextVar", s)
			}
			ctx, err := r.currentContext()
			if err != nil {
				return Value{}, err
			}
			if r.ioField(tst, tokCtx) != ctx {
				s, _ := r.tokenRepr(args[0])
				return Value{}, raise("ValueError", "%s was created in a different Context", s)
			}
			r.ioSetInt(tst, tokUsed, 1)
			return None, r.ctxSet(self, r.ioField(tst, tokOld))
		}),
	}
	ctxVarAttrs = []nativeAttr{{"name", true, methodFn("name", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.ctxState(args, ioContextVar, "name")
		if err != nil {
			return Value{}, err
		}
		return r.ioField(st, cvName), nil
	}), -1}}

	tokenMembers = []member{
		{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			return Value{}, raise("RuntimeError", "Tokens can only be created by ContextVars")
		})},
		method(ioToken, "__repr__", 0, 0, func(r *Runtime, st mem.Ref, self Value, args []Value) (Value, error) {
			s, err := r.tokenRepr(self)
			if err != nil {
				return Value{}, err
			}
			return r.newStr(s)
		}),
		{"__hash__", -1},
	}
	tokField := func(name string, i int) nativeAttr {
		return nativeAttr{name, false, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.ctxState(args, ioToken, name)
			if err != nil {
				return Value{}, err
			}
			v := r.ioField(st, i)
			if v.Kind == 0 {
				return r.tokenMissing()
			}
			return v, nil
		}), -1}
	}
	tokenAttrs = []nativeAttr{tokField("var", tokVar), tokField("old_value", tokOld)}

	modFn("_contextvars", "copy_context", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("copy_context", args, 0, 0); err != nil {
			return Value{}, err
		}
		ctx, err := r.currentContext()
		if err != nil {
			return Value{}, err
		}
		return r.newContext(Value{Kind: model.KDict, Payload: uint64(r.ctxVarsOf(ctx))})
	})
	hostMembers["_contextvars.ContextVar"] = ctxVarMembers
	spec("_contextvars").consts = func(r *Runtime) ([]moduleConst, error) {
		var consts []moduleConst
		alias := Value{Kind: model.KBuiltin, Payload: uint64(classGetitemAlias)}
		for _, c := range []struct {
			name    string
			members []member
			attrs   []nativeAttr
			alias   bool
		}{{"Context", ctxMembers, nil, false}, {"ContextVar", ctxVarMembers, ctxVarAttrs, true}, {"Token", tokenMembers, tokenAttrs, true}} {
			var extra []moduleConst
			var ms []member
			for _, m := range c.members {
				if m.id < 0 {
					extra = append(extra, moduleConst{m.name, None})
					continue
				}
				ms = append(ms, m)
			}
			if c.alias {
				cg, err := r.newDesc(descClass, alias, None, None)
				if err != nil {
					return nil, err
				}
				extra = append(extra, moduleConst{"__class_getitem__", cg})
			}
			cls, err := r.goClass("_contextvars", c.name, typeValue(tyObject), ms, extra...)
			if err != nil {
				return nil, err
			}
			r.hold(cls)
			if err := r.addNativeAttrs(cls, c.attrs); err != nil {
				return nil, err
			}
			if r.hostClasses == nil {
				r.hostClasses = map[string]Value{}
			}
			r.forever(cls)
			r.hostClasses["_contextvars."+c.name] = cls
			r.markFinal(cls, "_contextvars."+c.name)
			consts = append(consts, moduleConst{c.name, cls})
		}
		missing, err := r.tokenMissing()
		if err != nil {
			return nil, err
		}
		if err := r.dictSetStr(r.clsDict(mem.Ref(r.ctxClass("Token").Payload)), "MISSING", missing); err != nil {
			return nil, err
		}
		return consts, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit15) }
