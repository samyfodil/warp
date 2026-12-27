package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// atexit is Modules/atexitmodule.c: the callbacks in registration order, unregister leaving an empty
// slot (so _ncallbacks still counts it), run newest first when the run ends, a failing one reported
// through sys.unraisablehook.

type atexitCB struct {
	fn, args, kwargs Value
}

// atexitCallFuncs is atexit_callfuncs: every callback, newest first, then none.
func (r *Runtime) atexitCallFuncs() error {
	for i := len(r.atexit) - 1; i >= 0; i-- {
		if i >= len(r.atexit) {
			continue
		}
		cb := r.atexit[i]
		if cb == nil {
			continue
		}
		var kwn []string
		var kwv []Value
		if cb.kwargs.Kind == model.KDict {
			keys, vals := r.dictRecords(mem.Ref(cb.kwargs.Payload))
			for j, k := range keys {
				name, _ := r.strValue(k)
				kwn = append(kwn, name)
				kwv = append(kwv, vals[j])
			}
		}
		fn := cb.fn
		r.hold(fn)
		if _, err := r.callKw(fn, r.tupleItems(cb.args), kwn, kwv); err != nil {
			if _, isPy := err.(*PyError); !isPy {
				return err
			}
			r.unraisableMsg(fn, err, "Exception ignored in atexit callback")
		}
	}
	r.dropAtexit()
	return nil
}

func lazyInit6() {
	register := modFn("atexit", "register", nil)
	reg := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "register() takes at least 1 argument (0 given)")
		}
		if !r.isCallable(args[0]) {
			return Value{}, raise("TypeError", "the first argument must be callable")
		}
		rest, err := r.newTuple(args[1:])
		if err != nil {
			return Value{}, err
		}
		r.hold(rest)
		kwargs := None
		if len(kwn) > 0 {
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			r.hold(d)
			for i, k := range kwn {
				if err := r.dictSetStr(mem.Ref(d.Payload), k, kwv[i]); err != nil {
					return Value{}, err
				}
			}
			kwargs = d
		}
		r.own(args[0])
		r.own(rest)
		r.own(kwargs)
		r.atexit = append(r.atexit, &atexitCB{args[0], rest, kwargs})
		return args[0], nil
	}
	builtins[register].fn = func(r *Runtime, args []Value) (Value, error) { return reg(r, args, nil, nil) }
	builtins[register].kw = reg
	modFn("atexit", "unregister", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("unregister", args, 1, 1); err != nil {
			return Value{}, err
		}
		for i := 0; i < len(r.atexit); i++ {
			cb := r.atexit[i]
			if cb == nil {
				continue
			}
			eq, err := r.equal(cb.fn, args[0])
			if err != nil {
				return Value{}, err
			}
			if eq && i < len(r.atexit) && r.atexit[i] != nil {
				r.disownAtexit(r.atexit[i])
				r.atexit[i] = nil
			}
		}
		return None, nil
	})
	modFn("atexit", "_run_exitfuncs", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_run_exitfuncs", args, 0, 0); err != nil {
			return Value{}, err
		}
		return None, r.atexitCallFuncs()
	})
	modFn("atexit", "_clear", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_clear", args, 0, 0); err != nil {
			return Value{}, err
		}
		r.dropAtexit()
		return None, nil
	})
	modFn("atexit", "_ncallbacks", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("_ncallbacks", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(int64(len(r.atexit))), nil
	})
	spec("atexit").consts = func(r *Runtime) ([]moduleConst, error) {
		doc, err := r.newStr("allow programmer to define multiple exit functions to be executed\nupon normal program termination.\n\nTwo public functions, register and unregister, are defined.\n")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"__doc__", doc}}, nil
	}
}

func (r *Runtime) disownAtexit(cb *atexitCB) {
	r.disown(cb.fn)
	r.disown(cb.args)
	r.disown(cb.kwargs)
}

// dropAtexit lets go of every registered callback.
func (r *Runtime) dropAtexit() {
	for _, cb := range r.atexit {
		if cb != nil {
			r.disownAtexit(cb)
		}
	}
	r.atexit = nil
}

func init() { lazyInits = append(lazyInits, lazyInit6) }
