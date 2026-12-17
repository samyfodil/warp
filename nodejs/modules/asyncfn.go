package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/agen"
)

// Node's async functions of the module loaders written in Go as continuations, as fs's are
// (fs/asyncfn.go): a call has an agen state, whose promise the call returns, and each await goes on
// in a Go closure run in the function's frame at the await, so a trace taken there shows the
// function resumed and the async functions awaiting it. A Value a continuation uses is one it kept.

const (
	acCont   = agen.MFields + iota // the key in asyncFns.conts of the Go code that goes on after the await
	acFields = iota
)

// asyncFns are the machines of a Runtime's async calls and their pending continuations.
type asyncFns struct {
	m     *agen.Machines
	kind  int
	conts map[int]asyncCont
	next  int
}

// asyncCont is what goes on after an await: k, in the frame at site with receiver this.
type asyncCont struct {
	site js.FrameSite
	this js.Value
	k    func(ok bool, v js.Value) error
}

// asyncCall is a call of one of node's async functions written in Go.
type asyncCall struct {
	m  *mod
	st js.Value
}

func (m *mod) asyncFns() (*asyncFns, error) {
	if m.async != nil {
		return m.async, nil
	}
	a, err := agen.Of(m.r)
	if err != nil {
		return nil, err
	}
	m.async = &asyncFns{m: a, conts: map[int]asyncCont{}}
	m.async.kind = a.Register(agen.Kind{Step: m.asyncStep})
	return m.async, nil
}

// callAsync calls the async function callee with this, whose body runs in its frame at site up to its
// first await: what the body throws before then rejects the promise the call returns.
func (m *mod) callAsync(site js.FrameSite, this, callee js.Value, body func(f asyncCall) error) (js.Value, error) {
	a, err := m.asyncFns()
	if err != nil {
		return js.Value{}, err
	}
	st, err := a.m.Async(a.kind, acFields)
	if err != nil {
		return js.Value{}, err
	}
	f := asyncCall{m, st.Keep()}
	if err := m.r.InFrameOf(site, this, callee, func() error { return body(f) }); err != nil {
		if err := a.m.EndErr(f.st, err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(f.st, agen.MPromise), nil
}

// await suspends f on v at its await at site, called with this: k goes on with how v settled, in f's
// frame at site, what it throws rejecting f's promise.
func (f asyncCall) await(v js.Value, site js.FrameSite, this js.Value, k func(ok bool, v js.Value) error) error {
	a := f.m.async
	a.next++
	a.conts[a.next] = asyncCont{site, this.Keep(), k}
	if err := f.st.SetInternalFieldNumber(acCont, float64(a.next)); err != nil {
		return err
	}
	if err := f.m.r.AsyncFrame(f.st, site, this, agen.Field(f.st, agen.MPromise)); err != nil {
		return err
	}
	return a.m.Await(f.st, v, 0)
}

// then is an await of v at site that throws a rejection on: k goes on with the value.
func (f asyncCall) then(v js.Value, site js.FrameSite, this js.Value, k func(v js.Value) error) error {
	return f.await(v, site, this, func(ok bool, v js.Value) error {
		if !ok {
			return f.m.r.Throw(v)
		}
		return k(v)
	})
}

// ret returns v, a promise adopted.
func (f asyncCall) ret(v js.Value) error { return f.m.async.m.End(f.st, agen.Normal(v)) }

func (m *mod) asyncStep(st js.Value, _ int, ok bool, v js.Value) error {
	a := m.async
	key := agen.IntField(st, acCont)
	c := a.conts[key]
	delete(a.conts, key)
	if err := m.r.InFrame(c.site, c.this, func() error { return c.k(ok, v) }); err != nil {
		return a.m.EndErr(st, err)
	}
	return nil
}
