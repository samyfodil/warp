// Package fetch is the Fetch Standard as node has it (undici's behaviour and messages): Headers,
// Request, Response, FormData and fetch, and undici's MessageEvent. The network goes through the host (internal/hostnet), over
// HTTP/1.1 as undici speaks it.
package fetch

import (
	"errors"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/blob"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/webstreams"
)

// state is one runtime's interfaces, intrinsics and transport.
type state struct {
	r *js.Runtime

	headersClass, requestClass, responseClass, formDataClass    *webidl.Class
	messageEventClass                                           *webidl.Class
	eventCtor, isFrozen, freeze                                 js.Value
	headersEntries, headersIteratorProto, formDataIteratorProto js.Value

	ownKeys, getOwnPropertyDescriptor, jsonParse, jsonStringify js.Value
	urlSearchParams, readableStream, transformStream            js.Value
	uint8ArrayCtor, fileCtor, weakRef, urlCtor                  js.Value

	fns map[string]js.Value
	cl  *client
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	s := &state{r: r, fns: map[string]js.Value{}}
	r.SetData(stateKey{}, s)
	if err := r.Unscoped(s.init); err != nil {
		r.SetData(stateKey{}, nil)
		return nil, err
	}
	return s, nil
}

func (s *state) init() error {
	r := s.r
	path := func(p ...string) (js.Value, error) {
		v, err := r.Get(p[0])
		for _, k := range p[1:] {
			if err != nil {
				return js.Value{}, err
			}
			v, err = v.Get(k)
		}
		return v, err
	}
	for _, in := range []struct {
		dst *js.Value
		p   []string
	}{
		{&s.ownKeys, []string{"Reflect", "ownKeys"}},
		{&s.getOwnPropertyDescriptor, []string{"Reflect", "getOwnPropertyDescriptor"}},
		{&s.jsonParse, []string{"JSON", "parse"}},
		{&s.jsonStringify, []string{"JSON", "stringify"}},
		{&s.isFrozen, []string{"Object", "isFrozen"}},
		{&s.freeze, []string{"Object", "freeze"}},
		{&s.uint8ArrayCtor, []string{"Uint8Array"}},
		{&s.weakRef, []string{"WeakRef"}},
		{&s.urlSearchParams, []string{"URLSearchParams"}},
		{&s.urlCtor, []string{"URL"}},
	} {
		v, err := path(in.p...)
		if err != nil {
			return err
		}
		*in.dst = v
	}
	ws, err := webstreams.Exports(r)
	if err != nil {
		return err
	}
	if s.readableStream, err = ws.Get("ReadableStream"); err != nil {
		return err
	}
	if s.transformStream, err = ws.Get("TransformStream"); err != nil {
		return err
	}
	if _, s.fileCtor, err = blob.Classes(r); err != nil {
		return err
	}
	fns := map[string]js.Func{
		"bytesPull":     s.bytesPull,
		"consumed":      s.consumed,
		"formPull":      s.formPull,
		"abortFollower": s.abortFollower,
		// rejectLast(promise, ..., reason)
		"rejectLast": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, r.RejectPromise(call.Argument(0), call.Argument(len(call.Arguments)-1))
		},
		// enqueueLast(controller, bytes) enqueues what a read produced.
		"enqueueLast": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, webstreams.Enqueue(r, call.Argument(0), call.Argument(len(call.Arguments)-1))
		},
	}
	for name, f := range fns {
		v, err := r.NewScopedFunction(name, f)
		if err != nil {
			return err
		}
		s.fns[name] = v
	}
	for name, f := range s.fetchFns() {
		v, err := r.NewFunction(name, f)
		if err != nil {
			return err
		}
		s.fns[name] = v
	}
	for _, def := range []func() error{s.defineHeaders, s.defineFormData, s.defineRequest, s.defineResponse, s.defineMessageEvent} {
		if err := def(); err != nil {
			return err
		}
	}
	return nil
}

// ── promises and errors ─────────────────────────────────────────────────────────────────────────

func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) && ex.Value().Runtime() != nil {
		return ex.Value(), true
	}
	return js.Value{}, false
}

func (s *state) resolved(v js.Value) (js.Value, error) {
	p, err := s.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, s.r.ResolvePromise(p, v)
}

func (s *state) rejected(v js.Value) (js.Value, error) {
	p, err := s.r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	return p, s.r.RejectPromise(p, v)
}

// rejectedWith is a promise rejected with what err throws, or err when it is no throw.
func (s *state) rejectedWith(err error) (js.Value, error) {
	v, ok := thrown(err)
	if !ok {
		return js.Value{}, err
	}
	return s.rejected(v)
}

func (s *state) domException(msg, name string) (js.Value, error) {
	m, err := builtin.Require(s.r, "internal/per_context/domexception")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := m.Get("DOMException")
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(ctor, s.val(msg), s.val(name))
}

// urlError is the error new URL(input) throws, a failed parse's cause.
func (s *state) urlError(input string) (js.Value, error) {
	_, err := s.r.New(s.urlCtor, s.val(input))
	if v, ok := thrown(err); ok {
		return v, nil
	}
	if err != nil {
		return js.Value{}, err
	}
	return s.r.NewError("TypeError", "Invalid URL")
}

// errorWithCause is new TypeError(msg, { cause }).
func (s *state) errorWithCause(msg string, cause js.Value) (js.Value, error) {
	opts, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("cause", cause); err != nil {
		return js.Value{}, err
	}
	return s.r.NewErrorWithOptions("TypeError", msg, opts)
}

func (s *state) throwWithCause(msg string, cause js.Value) error {
	e, err := s.errorWithCause(msg, cause)
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

func (s *state) newAbortController() (js.Value, error) {
	m, err := builtin.Require(s.r, "internal/abort_controller")
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := m.Get("AbortController")
	if err != nil {
		return js.Value{}, err
	}
	return s.r.New(ctor)
}

// ── wiring ──────────────────────────────────────────────────────────────────────────────────────

// Exports are the interfaces and fetch, by name.
func Exports(r *js.Runtime) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range []*webidl.Class{s.headersClass, s.requestClass, s.responseClass, s.formDataClass, s.messageEventClass} {
		if err := o.Set(c.Name, c.Ctor); err != nil {
			return js.Value{}, err
		}
	}
	fast, err := r.NewFunction("createFastMessageEvent", s.createFastMessageEvent)
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("createFastMessageEvent", fast)
}

// Fetch is the global fetch function.
func Fetch(r *js.Runtime) (js.Value, error) {
	f, err := r.NewFunction("fetch", func(call js.FunctionCall) (js.Value, error) {
		s, err := get(r)
		if err != nil {
			return js.Value{}, err
		}
		return s.fetch(call)
	})
	if err != nil {
		return js.Value{}, err
	}
	length, err := r.ToValue(1)
	if err != nil {
		return js.Value{}, err
	}
	return f, f.DefineDataProperty("length", length, false, false, true)
}

func init() {
	require.RegisterCoreModule("internal/fetch", func(r *js.Runtime, module js.Value) error {
		exports, err := Exports(r)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}
