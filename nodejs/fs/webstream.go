package fs

import (
	stderrors "errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// FileHandle.readableWebStream (lib/internal/fs/promises.js): a byte ReadableStream whose pull reads
// into the request's view with the handle's read, holding a reference on the handle until the end
// of the file or a cancel, and canceled as the handle closes.

// The state the stream's source functions share, in internal fields.
const (
	wsHandle = iota
	wsRead   // this.read when the stream was made
	wsUnref  // this[kUnref] then
	wsStream
	wsFields
)

// webStreamFns are the source's functions, made once.
type webStreamFns struct {
	pull, cancel, onClose *js.FunctionTemplate
	pulled                js.Value
}

func (a *api) webStreamFns() (*webStreamFns, error) {
	if a.webFns != nil {
		return a.webFns, nil
	}
	r := a.r
	f := &webStreamFns{}
	var err error
	if f.pull, err = r.NewFunctionTemplate("pull", 1, a.webPull); err != nil {
		return nil, err
	}
	if f.cancel, err = r.NewFunctionTemplate("cancel", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.webDone(c.Data)
	}); err != nil {
		return nil, err
	}
	if f.onClose, err = r.NewFunctionTemplate("", 0, func(c js.FunctionCall) (js.Value, error) {
		stream, err := c.Data.GetInternalField(wsStream)
		if err != nil {
			return js.Value{}, err
		}
		_, err = webstreams.Cancel(r, stream, js.Value{})
		return js.Value{}, err
	}); err != nil {
		return nil, err
	}
	pulled, err := r.NewScopedMethod("", 3, a.webPulled)
	if err != nil {
		return nil, err
	}
	f.pulled = pulled.Keep()
	a.webFns = f
	return f, nil
}

func (a *api) invalidState(msg string) error {
	return errors.Coded(a.r, "Error", "ERR_INVALID_STATE", "Invalid state: "+msg)
}

func (a *api) fhReadableWebStream(c js.FunctionCall) (js.Value, error) {
	r, this, k := a.r, c.This, &a.fh.keys
	fd, err := this.GetKey(k.kFd)
	if err != nil {
		return js.Value{}, err
	}
	closing, err := this.GetKey(k.kClosePromise)
	if err != nil {
		return js.Value{}, err
	}
	locked, err := this.GetKey(k.kLocked)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case fd.StrictEquals(a.val(-1)):
		return js.Value{}, a.invalidState("The FileHandle is closed")
	case closing.ToBoolean():
		return js.Value{}, a.invalidState("The FileHandle is closing")
	case locked.ToBoolean():
		return js.Value{}, a.invalidState("The FileHandle is locked")
	}
	if err := this.SetKey(k.kLocked, true); err != nil {
		return js.Value{}, err
	}
	if options := c.Argument(0); !options.IsUndefined() {
		if options.IsNull() {
			return js.Value{}, r.ThrowTypeError("Cannot read properties of null (reading 'type')")
		}
		typ, err := options.Get("type")
		if err != nil {
			return js.Value{}, err
		}
		if !typ.IsUndefined() && !typ.IsString() {
			return js.Value{}, errors.ArgType(r, "options.type", []string{"string"}, typ)
		}
		if !typ.IsString() || typ.String() != "bytes" {
			if err := warning.Emit(r, "A non-\"bytes\" options.type has no effect. A byte-oriented steam is always created.",
				"ExperimentalWarning", ""); err != nil {
				return js.Value{}, err
			}
		}
	}
	read, err := this.Get("read")
	if err != nil {
		return js.Value{}, err
	}
	unref, err := this.GetKey(a.fh.keys.kUnref)
	if err != nil {
		return js.Value{}, err
	}
	if !read.IsFunction() || !unref.IsFunction() {
		return js.Value{}, r.ThrowTypeError("Bind must be called on a function")
	}
	fns, err := a.webStreamFns()
	if err != nil {
		return js.Value{}, err
	}
	st, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalFieldCount(wsFields); err != nil {
		return js.Value{}, err
	}
	for i, v := range []js.Value{this, read, unref} {
		if err := st.SetInternalField(i, v); err != nil {
			return js.Value{}, err
		}
	}
	source, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	pull, err := fns.pull.New(st)
	if err != nil {
		return js.Value{}, err
	}
	cancel, err := fns.cancel.New(st)
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"type", a.val("bytes")}, {"autoAllocateChunkSize", a.val(16384)}, {"pull", pull}, {"cancel", cancel}} {
		if err := source.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	mod, err := a.require("internal/webstreams/readablestream")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := mod.Get("ReadableStream")
	if err != nil {
		return js.Value{}, err
	}
	readable, err := r.New(ctor, source)
	if err != nil {
		return js.Value{}, err
	}
	if err := st.SetInternalField(wsStream, readable); err != nil {
		return js.Value{}, err
	}
	ref, err := this.GetKey(a.fh.keys.kRef)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := ref.Call(this); err != nil {
		return js.Value{}, err
	}
	once, err := this.Get("once")
	if err != nil {
		return js.Value{}, err
	}
	onClose, err := fns.onClose.New(st)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := once.Call(this, a.val("close"), onClose); err != nil {
		return js.Value{}, err
	}
	return readable, nil
}

// webPull is the source's async pull(controller): the handle's read into
// controller.byobRequest.view, then webPulled.
func (a *api) webPull(c js.FunctionCall) (js.Value, error) {
	p, err := a.webRead(c.Data, c.Argument(0))
	if err != nil {
		var ex *js.Exception
		if stderrors.As(err, &ex) {
			return a.promiseStatic("reject", ex.Value())
		}
		return js.Value{}, err
	}
	return p, nil
}

func (a *api) webRead(st, controller js.Value) (js.Value, error) {
	req, err := a.member(controller, "byobRequest")
	if err != nil {
		return js.Value{}, err
	}
	view, err := a.member(req, "view")
	if err != nil {
		return js.Value{}, err
	}
	offset, err := a.member(view, "byteOffset")
	if err != nil {
		return js.Value{}, err
	}
	length, err := a.member(view, "byteLength")
	if err != nil {
		return js.Value{}, err
	}
	handle, err := st.GetInternalField(wsHandle)
	if err != nil {
		return js.Value{}, err
	}
	read, err := st.GetInternalField(wsRead)
	if err != nil {
		return js.Value{}, err
	}
	res, err := read.Call(handle, view, offset, length)
	if err != nil {
		return js.Value{}, err
	}
	if res, err = a.promiseStatic("resolve", res); err != nil {
		return js.Value{}, err
	}
	fns, err := a.webStreamFns()
	if err != nil {
		return js.Value{}, err
	}
	return a.r.ThenBound(res, fns.pulled, js.Value{}, st, controller)
}

// webPulled(st, controller, { bytesRead }) is the rest of pull: at the end of the file the handle
// is let go and the stream closed; the request is answered with what was read.
func (a *api) webPulled(c js.FunctionCall) (js.Value, error) {
	st, controller, res := c.Argument(0), c.Argument(1), c.Argument(2)
	if res.IsNullish() {
		return js.Value{}, a.r.ThrowTypeError("Cannot destructure property 'bytesRead' of '(intermediate value)' as it is %s.", res.String())
	}
	n, err := res.Get("bytesRead")
	if err != nil {
		return js.Value{}, err
	}
	if f, _ := n.ToNumber(); n.IsNumber() && f == 0 {
		if err := a.webDone(st); err != nil {
			return js.Value{}, err
		}
		if _, err := a.invoke(controller, "close"); err != nil {
			return js.Value{}, err
		}
	}
	req, err := a.member(controller, "byobRequest")
	if err != nil {
		return js.Value{}, err
	}
	_, err = a.invoke(req, "respond", n)
	return js.Value{}, err
}

// webDone is ondone, this[kUnref] bound to the handle.
func (a *api) webDone(st js.Value) error {
	handle, err := st.GetInternalField(wsHandle)
	if err != nil {
		return err
	}
	unref, err := st.GetInternalField(wsUnref)
	if err != nil {
		return err
	}
	_, err = unref.Call(handle)
	return err
}

// member is o[name], with V8's TypeError for a nullish o.
func (a *api) member(o js.Value, name string) (js.Value, error) {
	if o.IsNullish() {
		return js.Value{}, a.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), name)
	}
	return o.Get(name)
}

// invoke is o[name](...args).
func (a *api) invoke(o js.Value, name string, args ...js.Value) (js.Value, error) {
	f, err := a.member(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return a.call(o, f, name, args...)
}

// call is the call of f, read as o's member, once its arguments are evaluated: o.m(args) reads
// o.m first and finds it is no function only after. callee names it in the TypeError.
func (a *api) call(o, f js.Value, callee string, args ...js.Value) (js.Value, error) {
	if !f.IsFunction() {
		return js.Value{}, a.r.ThrowTypeError("%s is not a function", callee)
	}
	return f.Call(o, args...)
}
