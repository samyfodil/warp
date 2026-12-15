package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// abortSignal is node's lib/internal/streams/add-abort-signal.js.
type abortSignal struct {
	r       *js.Runtime
	u       *utils
	onAbort *js.FunctionTemplate
}

func (s *abortSignal) isSignal(signal js.Value) (bool, error) {
	if !isObjectType(signal) || signal.IsNull() {
		return false, nil
	}
	return signal.Has("aborted")
}

func (s *abortSignal) add(c js.FunctionCall) (js.Value, error) {
	signal, stream := c.Argument(0), c.Argument(1)
	ok, err := s.isSignal(signal)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, errors.ArgType(s.r, "signal", []string{"AbortSignal"}, signal)
	}
	s.u.err = nil
	isStream := s.u.isNode(stream) || s.u.isWebStream(stream)
	if err := s.u.err; err != nil {
		s.u.err = nil
		return js.Value{}, err
	}
	if !isStream {
		return js.Value{}, errors.ArgType(s.r, "stream", []string{"ReadableStream", "WritableStream", "Stream"}, stream)
	}
	return s.addNoValidate(c)
}

func (s *abortSignal) require(id, name string) (js.Value, error) {
	m, err := builtin.Require(s.r, id)
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}

func (s *abortSignal) addNoValidate(c js.FunctionCall) (js.Value, error) {
	signal, stream := c.Argument(0), c.Argument(1)
	ok, err := s.isSignal(signal)
	if err != nil || !ok {
		return stream, err
	}
	s.u.err = nil
	node := s.u.isNode(stream)
	if err := s.u.err; err != nil {
		s.u.err = nil
		return js.Value{}, err
	}
	nodeV, err := s.r.ToValue(node)
	if err != nil {
		return js.Value{}, err
	}
	data, err := s.r.NewArray(signal, stream, nodeV)
	if err != nil {
		return js.Value{}, err
	}
	onAbort, err := s.onAbort.New(data)
	if err != nil {
		return js.Value{}, err
	}
	aborted, err := signal.Get("aborted")
	if err != nil {
		return js.Value{}, err
	}
	if aborted.ToBoolean() {
		if _, err := onAbort.Call(js.Value{}); err != nil {
			return js.Value{}, err
		}
		return stream, nil
	}
	addAbortListener, err := s.require("internal/events/abort_listener", "addAbortListener")
	if err != nil {
		return js.Value{}, err
	}
	disposable, err := addAbortListener.Call(js.Value{}, signal, onAbort)
	if err != nil {
		return js.Value{}, err
	}
	dispose, err := s.r.Symbol("dispose")
	if err != nil {
		return js.Value{}, err
	}
	cb, err := disposable.GetKey(dispose)
	if err != nil {
		return js.Value{}, err
	}
	eos, err := builtin.Require(s.r, "internal/streams/end-of-stream")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := eos.Call(js.Value{}, stream, cb); err != nil {
		return js.Value{}, err
	}
	return stream, nil
}

// abort is onAbort: data is [signal, stream, whether stream is a node stream].
func (s *abortSignal) abort(c js.FunctionCall) (js.Value, error) {
	signal, err := at(c.Data, 0)
	if err != nil {
		return js.Value{}, err
	}
	stream, err := at(c.Data, 1)
	if err != nil {
		return js.Value{}, err
	}
	node, err := at(c.Data, 2)
	if err != nil {
		return js.Value{}, err
	}
	abortError, err := s.require("internal/errors", "AbortError")
	if err != nil {
		return js.Value{}, err
	}
	reason, err := signal.Get("reason")
	if err != nil {
		return js.Value{}, err
	}
	opts, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := opts.Set("cause", reason); err != nil {
		return js.Value{}, err
	}
	e, err := s.r.New(abortError, js.Value{}, opts)
	if err != nil {
		return js.Value{}, err
	}
	if node.ToBoolean() {
		destroy, err := stream.Get("destroy")
		if err != nil {
			return js.Value{}, err
		}
		return destroy.Call(stream, e)
	}
	f, err := stream.GetKey(s.u.kControllerErrorFunction)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(stream, e)
}

func loadAbortSignal(r *js.Runtime, module js.Value) error {
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	s := &abortSignal{r: r, u: u}
	if s.onAbort, err = r.NewFunctionTemplate("", 0, s.abort); err != nil {
		return err
	}
	exports, err := module.Get("exports")
	if err != nil {
		return err
	}
	add, err := goutil.ScopedFunction(r, "addAbortSignal", 2, s.add)
	if err != nil {
		return err
	}
	if err := exports.Set("addAbortSignal", add); err != nil {
		return err
	}
	noValidate, err := goutil.ScopedFunction(r, "", 2, s.addNoValidate)
	if err != nil {
		return err
	}
	return exports.Set("addAbortSignalNoValidate", noValidate)
}

func init() { builtin.RegisterInternal("internal/streams/add-abort-signal", loadAbortSignal) }
