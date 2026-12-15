package fs

import (
	stderrors "errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// The frames node's fs functions show in a stack trace: Go runs each function of node's fs lib in the
// frame the function has (js.Runtime.InFrame), moved to each of its calls that can throw or run
// JavaScript (MoveFrame), at the line and column of the call in node 23.11.1's lib (sites.go). A
// function hideStackFrames wraps has no frame of its own: its caller's frame is at the call, and
// what it throws has its stack recaptured from there (hide).

// site is the frame of the call s, made on first use.
func (a *api) site(s fsite) js.FrameSite {
	if a.fr == nil {
		a.fr = make([]js.FrameSite, len(fsSites))
	}
	if f := a.fr[s]; f != (js.FrameSite{}) {
		return f
	}
	d := fsSites[s]
	var f js.FrameSite
	switch {
	case d.method != "":
		f = a.r.MethodFrameSite(d.name, d.method, fsScripts[d.script], d.line, d.column)
	case d.construct:
		f = a.r.ConstructFrameSite(d.name, fsScripts[d.script], d.line, d.column)
	default:
		f = a.r.FrameSite(d.name, fsScripts[d.script], d.line, d.column)
	}
	a.fr[s] = f
	return f
}

// in runs fn in the frame of node's function at s, called with receiver this (the zero Value for
// none).
func (a *api) in(s fsite, this js.Value, fn func() error) error {
	return a.r.InFrame(a.site(s), this, fn)
}

// inV is in for a function with a result.
func inV[T any](a *api, s fsite, this js.Value, fn func() (T, error)) (T, error) {
	var v T
	err := a.in(s, this, func() (err error) {
		v, err = fn()
		return err
	})
	return v, err
}

// at moves the innermost frame to s, another call of its function.
func (a *api) at(s fsite) { a.r.MoveFrame(a.site(s)) }

// framed is fn run in the frame of node's function at s with the call's receiver.
func (a *api) framed(s fsite, fn js.Func) js.Func {
	return func(c js.FunctionCall) (js.Value, error) {
		return inV(a, s, c.This, func() (js.Value, error) { return fn(c) })
	}
}

// framedFn is the function mk makes of fn, run in the frame of node's function at s with the call's
// receiver, the function being the frame's: an export whose frame starts at s.
func (a *api) framedFn(mk funcMaker, name string, length int, s fsite, fn js.Func) (js.Value, error) {
	var self js.Value
	f, err := mk(name, length, func(c js.FunctionCall) (js.Value, error) {
		var v js.Value
		err := a.r.InFrameOf(a.site(s), c.This, self, func() (err error) {
			v, err = fn(c)
			return err
		})
		return v, err
	})
	if err != nil {
		return js.Value{}, err
	}
	self = f.Keep()
	return self, nil
}

// cbFrames are the frames a callback runs under once its operation is done: the oncomplete of the
// FSReqCallback that node's binding calls, then the plain calls from there down to the callback's.
type cbFrames struct {
	oncomplete fsite
	calls      []fsite
}

// outcome are the frames a callback runs under when its operation failed (err) or not (ok).
type outcome struct{ err, ok cbFrames }

var (
	madeCallback = cbFrames{oncomplete: sOncomplete}
	viaCallback  = outcome{madeCallback, madeCallback}
	viaStats     = outcome{cbFrames{oncomplete: sStatsOncompleteErr}, cbFrames{oncomplete: sStatsOncomplete}}
	viaStatfs    = outcome{cbFrames{oncomplete: sStatfsOncompleteErr}, cbFrames{oncomplete: sStatfsOncomplete}}
	viaOpendir   = outcome{cbFrames{oncomplete: sOpendirCallbackErr}, cbFrames{oncomplete: sOpendirCallbackOk}}
	viaFileTypes = outcome{cbFrames{sReaddirTypesErr, []fsite{sMadeCallback}}, cbFrames{sReaddirTypes, []fsite{sGetDirents, sOnce, sMadeCallback}}}
	viaRecursive = outcome{cbFrames{sReaddirTreeErr, []fsite{sMadeCallback}}, cbFrames{sReaddirTree, []fsite{sMadeCallback}}}
)

// reqObject is the FSReqCallback the frames of a callback have as oncomplete's receiver.
func (a *api) reqObject() (js.Value, error) {
	if a.req.IsUndefined() {
		req, err := a.r.NewObjectWithPrototype(a.dir.reqProto)
		if err != nil {
			return js.Value{}, err
		}
		a.req = req.Keep()
	}
	return a.req, nil
}

// readFileContext is a ReadFileContext, the receiver of its read's frame.
func (a *api) readFileContext() (js.Value, error) {
	if a.rfContext.IsUndefined() {
		ctor, err := goutil.Class(a.r, "ReadFileContext", 2, a.r.NewScopedFunction, func(js.FunctionCall) (js.Value, error) {
			return js.Value{}, nil
		})
		if err != nil {
			return js.Value{}, err
		}
		proto, err := ctor.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		ctx, err := a.r.NewObjectWithPrototype(proto)
		if err != nil {
			return js.Value{}, err
		}
		a.rfContext = ctx.Keep()
	}
	return a.rfContext, nil
}

// complete calls cb with args under f, as node's binding calls the callback of an operation done.
// An empty f.oncomplete is the frames of a callback that a tick calls, plain calls only.
func (a *api) complete(f cbFrames, cb js.Value, args ...js.Value) error {
	if f.oncomplete == 0 {
		return a.callsIn(f.calls, cb, args)
	}
	req, err := a.reqObject()
	if err != nil {
		return err
	}
	return a.in(f.oncomplete, req, func() error { return a.callsIn(f.calls, cb, args) })
}

func (a *api) callsIn(sites []fsite, cb js.Value, args []js.Value) error {
	if len(sites) == 0 {
		return call(cb, args...)
	}
	return a.in(sites[0], js.Value{}, func() error { return a.callsIn(sites[1:], cb, args) })
}

// hide is what node's hideStackFrames wrapper does with what its function threw: the stack
// recaptured from where the function was called, which the innermost frame is at, unless
// Error.stackTraceLimit is 0.
func (a *api) hide(err error) error {
	var ex *js.Exception
	if !stderrors.As(err, &ex) {
		return err
	}
	limit, gerr := goutil.Global(a.r, "Error", "stackTraceLimit")
	if gerr != nil {
		return gerr
	}
	if !limit.ToBoolean() {
		return err
	}
	if rerr := a.recapture(ex.Value()); rerr != nil {
		return rerr
	}
	return err
}

// recapture is ErrorCaptureStackTrace(e[, fn]): e's stack taken again, from here (or below fn's
// frame), under the header node renders.
func (a *api) recapture(e js.Value, fn ...js.Value) error {
	if a.captureStackTrace.IsUndefined() {
		prim, err := builtin.Primordials(a.r)
		if err != nil {
			return err
		}
		capture, err := prim.Get("ErrorCaptureStackTrace")
		if err != nil {
			return err
		}
		a.captureStackTrace = capture.Keep()
	}
	if _, err := a.captureStackTrace.Call(js.Value{}, append([]js.Value{e}, fn...)...); err != nil {
		return err
	}
	return errors.Restack(a.r, e)
}

// awaited is an async function of node's fs/promises at an await: "at async <this>.<name> (site)" in
// an async trace, which goes on along promise, the function's (the zero Value for the promise the
// await's failure rejects). A thrown one is the function resumed from an await and throwing at site.
type awaited struct {
	site    fsite
	this    js.Value
	promise js.Value
	thrown  bool
}

// throwAt is the async function resumed and throwing at s, called with this.
func throwAt(s fsite, this js.Value) awaited { return awaited{site: s, this: this, thrown: true} }

// lastAwait is the async function at its await at s, called with no receiver, whose promise no
// async function awaits (handleFdClose's then): an async trace ends there.
func (a *api) lastAwait(s fsite) awaited { return awaited{site: s, promise: a.fh.unawaited} }

// rejectAwaited rejects p with e, its binding's failure, as node's async functions do, chain the
// functions awaiting it from the innermost, each awaiting the next's promise, the outermost's being p:
// e rejects the binding's promise, handleErrorFromBinding recaptures its stack in its job (an async
// trace through the functions' awaits), and each await throws it on. A thrown first function has e's
// stack recaptured in its frame instead. With no chain, p is rejected with e as it is.
func (a *api) rejectAwaited(p, e js.Value, chain ...awaited) error {
	if len(chain) == 0 {
		return a.r.RejectPromise(p, e)
	}
	handler := a.fh.handleErrorFromBinding
	if at := chain[0]; at.thrown {
		chain = chain[1:]
		var err error
		if handler, err = a.r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
			e := c.Argument(0)
			if err := a.in(at.site, at.this, func() error { return a.recapture(e) }); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, a.r.Throw(e)
		}); err != nil {
			return err
		}
	}
	b, err := a.r.NewPendingPromise()
	if err != nil {
		return err
	}
	x, err := a.r.PromiseThen(b, js.Value{}, handler)
	if err != nil {
		return err
	}
	if len(chain) == 0 {
		if err := a.r.React(x, js.Value{}, a.fh.rejectWith, p); err != nil {
			return err
		}
		return a.r.RejectPromise(b, e)
	}
	for i, at := range chain {
		q := p
		if i < len(chain)-1 {
			if q, err = a.r.NewPendingPromise(); err != nil {
				return err
			}
		}
		fn := at.promise
		if fn.IsUndefined() {
			fn = q
		}
		if err := a.r.AsyncFrame(q, a.site(at.site), at.this, fn); err != nil {
			return err
		}
		if err := a.r.React(x, js.Value{}, a.fh.rejectWith, q); err != nil {
			return err
		}
		x = q
	}
	return a.r.RejectPromise(b, e)
}

// hiddenError is `new codes[code].HideStackFramesError(...args)`: node's error made with no stack,
// which only a hideStackFrames wrapper gives one.
func (a *api) hiddenError(code string, args ...js.Value) error {
	codes, err := a.internalErrors("codes")
	if err != nil {
		return err
	}
	class, err := codes.Get(code)
	if err != nil {
		return err
	}
	ctor, err := class.Get("HideStackFramesError")
	if err != nil {
		return err
	}
	e, err := a.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return a.r.Throw(e)
}
