package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/py/model"
)

// Coroutines are docs/56 §7.18: an async function's call is a generator cell of kind KCoro, and
// await is yield from over the awaitable's iterator.

func isGenLike(v Value) bool { return v.Kind == model.KGen || v.Kind == model.KCoro }

// warnUnawaited is _PyErr_WarnUnawaitedCoroutine: the RuntimeWarning of a coroutine finalized before
// it started, through warnings._warn_unawaited_coroutine when it is there; what fails is
// unraisable.
func (r *Runtime) warnUnawaited(coro Value) {
	warned := false
	w, err := r.importModule("warnings")
	if err == nil {
		if fn, ok := r.dictGetStr(r.moduleDict(w), "_warn_unawaited_coroutine"); ok {
			_, err = r.call(fn, []Value{coro})
			warned = err == nil || r.errIs(err, "RuntimeWarning")
		}
	}
	if err != nil {
		r.unraisable(coro, err)
	}
	if !warned {
		if err := r.warnSource("RuntimeWarning", fmt.Sprintf("coroutine '%s' was never awaited", r.genQualname(coro)), coro); err != nil {
			r.unraisable(coro, err)
		}
	}
}

// isIterator reports whether v answers next(): a builtin iterator, a generator, or an instance
// whose class defines __next__.
func (r *Runtime) isIterator(v Value) bool {
	if v.Kind == model.KIter || v.Kind == model.KGen {
		return true
	}
	_, ok := r.special(v, "__next__")
	return ok
}

// awaitable is the iterator `await v` delegates to: a coroutine itself, or what __await__ returns.
func (r *Runtime) awaitable(v Value) (Value, error) {
	if v.Kind == model.KCoro || v.Kind == model.KAGenAwait {
		return v, nil
	}
	// A generator whose code is marked CO_ITERABLE_COROUTINE (types.coroutine) is awaited itself.
	if v.Kind == model.KGen {
		if c, ok := r.fnProp(v, pkGenCode); ok && r.codeFlags(c)&coIterableCoroutine != 0 {
			return v, nil
		}
	}
	fn, ok := r.special(v, "__await__")
	if !ok {
		return Value{}, raise("TypeError", "object %s can't be used in 'await' expression", r.typeName(v))
	}
	it, err := r.callSpecial(fn, v)
	if err != nil {
		return Value{}, err
	}
	switch {
	case it.Kind == model.KCoro:
		return Value{}, raise("TypeError", "__await__() returned a coroutine")
	case !r.isIterator(it) && it.Kind != model.KAGenAwait:
		return Value{}, raise("TypeError", "__await__() returned non-iterator of type '%s'", r.typeName(it))
	}
	return it, nil
}

// asyncCall calls a dunder of an async protocol on v and makes its result awaitable; what names
// the protocol in the message when v lacks the method.
func (r *Runtime) asyncCall(v Value, name, missing string, args ...Value) (Value, error) {
	fn, ok := r.specialAny(v, name)
	if !ok {
		return Value{}, raise("TypeError", missing, r.typeName(v))
	}
	res, err := r.callSpecial(fn, v, args...)
	if err != nil {
		return Value{}, err
	}
	return r.awaitable(res)
}

func (r *Runtime) getAIter(v Value) (Value, error) {
	fn, ok := r.specialAny(v, "__aiter__")
	if !ok {
		return Value{}, raise("TypeError", "'async for' requires an object with __aiter__ method, got %s", r.typeName(v))
	}
	it, err := r.callSpecial(fn, v)
	if err != nil {
		return Value{}, err
	}
	if _, ok := r.specialAny(it, "__anext__"); !ok {
		return Value{}, raise("TypeError", "'async for' received an object from __aiter__ that does not implement __anext__: %s", r.typeName(it))
	}
	return it, nil
}

// aWithEnter is async with's entry: __aexit__ bound into exit, and __aenter__()'s awaitable.
func (r *Runtime) aWithEnter(mgr Value) (Value, Value, error) {
	enter, ok1 := r.special(mgr, "__aenter__")
	exit, ok2 := r.special(mgr, "__aexit__")
	if !ok1 {
		return Value{}, Value{}, raise("TypeError", "'%s' object does not support the asynchronous context manager protocol", r.typeName(mgr))
	}
	if !ok2 {
		return Value{}, Value{}, raise("TypeError", "'%s' object does not support the asynchronous context manager protocol (missed __aexit__ method)", r.typeName(mgr))
	}
	res, bound, err := r.withEnter(mgr, enter, exit)
	if err != nil {
		return Value{}, Value{}, err
	}
	aw, err := r.awaitable(res)
	return aw, bound, err
}

// withEnter is a with statement's entry, of mgr whose class has enter and exit: both read through
// mgr, enter first, as _PyObject_LookupSpecial reads them (a descriptor's __get__ runs Python), then
// enter called. bound is exit read through mgr, which the statement's end calls.
func (r *Runtime) withEnter(mgr, enter, exit Value) (res, bound Value, err error) {
	// A function binds without running Python, so it is called with mgr instead.
	fn := isMethod(enter)
	if !fn {
		if enter, err = r.bindSpecial(enter, mgr); err != nil {
			return Value{}, Value{}, err
		}
		r.hold(enter)
	}
	if bound, err = r.bindSpecial(exit, mgr); err != nil {
		return Value{}, Value{}, err
	}
	r.hold(bound)
	if fn {
		res, err = r.callSpecial(enter, mgr)
	} else {
		res, err = r.call(enter, nil)
	}
	return res, bound, err
}

// callAwaitable calls fn and makes its result awaitable, as __aexit__'s is.
func (r *Runtime) callAwaitable(fn Value, args []Value) (Value, error) {
	res, err := r.call(fn, args)
	if err != nil {
		return Value{}, err
	}
	return r.awaitable(res)
}

func coroMethods() {
	for _, name := range []string{"send", "throw", "close"} {
		methods[methodKey{model.KCoro, name}] = methods[methodKey{model.KGen, name}]
	}
	// The awaitable a coroutine's __await__ returns iterates the same frame, as a generator.
	def("__await__", model.KCoro, func(r *Runtime, args []Value) (Value, error) {
		if err := arity("__await__", args[1:], 0, 0); err != nil {
			return Value{}, err
		}
		return Value{Kind: model.KGen, Payload: args[0].Payload}, nil
	})
}
