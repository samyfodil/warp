package fs

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/agen"
)

// Node's async functions written in Go as continuations, cp.js's: a call has an agen state, whose
// promise the call returns, and each await goes on in a Go closure run in the function's frame at
// the await, so a trace taken there shows the function resumed and the async functions awaiting it.
// A Value a continuation uses is one it kept.

const (
	gaSite   = agen.MFields + iota // the pending await's site
	gaCont                         // the key in fhState.conts of the Go code that goes on after it
	gaIter                         // a for await's iterator, agen.ItFields of them
	gaEnd    = gaIter + agen.ItFields
	gaFields = gaEnd - agen.MFields
)

// asyncCall is a call of one of node's async functions written in Go.
type asyncCall struct {
	a  *api
	st js.Value
}

// callAsync calls the async function whose body runs in its frame from site up to its first await:
// what the body throws before then rejects the promise the call returns.
func (a *api) callAsync(site fsite, body func(f asyncCall) error) (js.Value, error) {
	m := a.fh.m
	st, err := m.Async(a.fh.kGoAsync, gaFields)
	if err != nil {
		return js.Value{}, err
	}
	f := asyncCall{a, st.Keep()}
	if err := a.in(site, js.Value{}, func() error { return body(f) }); err != nil {
		if err := m.EndErr(f.st, err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(f.st, agen.MPromise), nil
}

// suspend makes k what goes on after f's await at site, returning its key.
func (f asyncCall) suspend(site fsite, k func(ok bool, v js.Value) error) (int, error) {
	s := f.a.fh
	s.nextCont++
	key := s.nextCont
	s.conts[key] = k
	if err := f.st.SetInternalFieldNumber(gaSite, float64(site)); err != nil {
		return key, err
	}
	if err := f.st.SetInternalFieldNumber(gaCont, float64(key)); err != nil {
		return key, err
	}
	return key, f.a.r.AsyncFrame(f.st, f.a.site(site), js.Value{}, agen.Field(f.st, agen.MPromise))
}

// await suspends f on v at its await at site: k goes on with how v settled, in f's frame at site,
// what it throws rejecting f's promise.
func (f asyncCall) await(v js.Value, site fsite, k func(ok bool, v js.Value) error) error {
	if _, err := f.suspend(site, k); err != nil {
		return err
	}
	return f.a.fh.m.Await(f.st, v, 0)
}

// then is await of v at site that throws a rejection on: k goes on with the value.
func (f asyncCall) then(v js.Value, site fsite, k func(v js.Value) error) error {
	return f.await(v, site, f.orThrow(k))
}

func (f asyncCall) orThrow(k func(v js.Value) error) func(ok bool, v js.Value) error {
	return func(ok bool, v js.Value) error {
		if !ok {
			return f.throw(v)
		}
		return k(v)
	}
}

// next is a for await's step of the iterator GetAsyncIterator put at gaIter, awaited at site: k
// goes on with the step's result, a rejection thrown without closing the iterator.
func (f asyncCall) next(site fsite, k func(res js.Value) error) error {
	if _, err := f.suspend(site, f.orThrow(k)); err != nil {
		return err
	}
	return f.a.fh.m.IterNext(f.st, gaIter, js.Value{}, false, 0)
}

// closeThrow is a for await at site left by v thrown: the iterator closed, then v thrown.
func (f asyncCall) closeThrow(site fsite, v js.Value) error {
	v = v.Keep()
	key, err := f.suspend(site, func(bool, js.Value) error { return f.throw(v) })
	if err != nil {
		return err
	}
	awaits, err := f.a.fh.m.AsyncClose(f.st, gaIter, agen.Throwing(v), 0)
	if err != nil || awaits {
		return err
	}
	delete(f.a.fh.conts, key)
	return f.throw(v)
}

// ret returns v, a promise adopted.
func (f asyncCall) ret(v js.Value) error { return f.a.fh.m.End(f.st, agen.Normal(v)) }

// retAt returns what call returns, made at site.
func (f asyncCall) retAt(site fsite, call func() (js.Value, error)) error {
	f.a.at(site)
	v, err := call()
	if err != nil {
		return err
	}
	return f.ret(v)
}

// throw ends f with v thrown.
func (f asyncCall) throw(v js.Value) error { return f.a.fh.m.End(f.st, agen.Throwing(v)) }

func (a *api) goAsyncStep(st js.Value, _ int, ok bool, v js.Value) error {
	s := a.fh
	key := agen.IntField(st, gaCont)
	k := s.conts[key]
	delete(s.conts, key)
	if err := a.in(fsite(agen.IntField(st, gaSite)), js.Value{}, func() error { return k(ok, v) }); err != nil {
		return s.m.EndErr(st, err)
	}
	return nil
}
