package buffer

import (
	stderrors "errors"
	"math/big"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// The frames node's buffer functions show in a stack trace. Buffer's functions are hot, so most run
// in no frame of their own: an error Go makes has its stack taken again on its way out, in node's
// frames where node throws it (thrown), and a conversion that can run the program's code or throw
// (valueOf, a getter, a Symbol's ToNumber) runs in the frames node makes it from (within). A chain
// of frames is innermost first, as a stack trace lists them; its methods' frames show this, the
// encoding ops' frames the ops object, and a write wrapper's frame is the wrapper's call.

// site is the frame of the call b, made on first use.
func (s *state) site(b bsite) js.FrameSite {
	if s.frames == nil {
		s.frames = make([]js.FrameSite, len(siteTable))
	}
	if f := s.frames[b]; f != (js.FrameSite{}) {
		return f
	}
	d := siteTable[b]
	var f js.FrameSite
	switch {
	case d.construct:
		f = s.r.ConstructFrameSite(d.name, scripts[d.script], d.line, d.column)
	case d.as != "":
		f = s.r.MethodFrameSite(d.name, d.as, scripts[d.script], d.line, d.column)
	default:
		f = s.r.FrameSite(d.name, scripts[d.script], d.line, d.column)
	}
	s.frames[b] = f
	return f
}

// in runs fn in the frame of b; move moves that frame on to another call of the same function.
func (s *state) in(b bsite, this js.Value, fn func() error) error {
	d := siteTable[b]
	switch {
	case d.wrapper:
		return s.r.InFrameOf(s.site(b), this, s.writers[d.enc], fn)
	case d.ops:
		return s.r.InFrame(s.site(b), s.opsObject(), fn)
	case d.method:
		return s.r.InFrame(s.site(b), this, fn)
	}
	return s.r.InFrame(s.site(b), js.Value{}, fn)
}

func (s *state) move(b bsite) { s.r.MoveFrame(s.site(b)) }

// within runs fn in the frames of chain.
func (s *state) within(this js.Value, chain []bsite, fn func() error) error {
	if len(chain) == 0 {
		return fn()
	}
	return s.in(chain[len(chain)-1], this, func() error { return s.within(this, chain[:len(chain)-1], fn) })
}

// opsObject is the receiver of the encoding ops' functions, a plain object.
func (s *state) opsObject() js.Value {
	if s.ops.IsUndefined() {
		if o, err := s.r.NewObject(); err == nil {
			s.ops = o.Keep()
		}
	}
	return s.ops
}

// thrown is err, an error Go made, its stack taken again in the frames of chain when
// Error.stackTraceLimit is set, as node's throw there has it.
func (s *state) thrown(err error, this js.Value, chain ...bsite) error {
	var ex *js.Exception
	if !stderrors.As(err, &ex) {
		return err
	}
	limit, gerr := goutil.Global(s.r, "Error", "stackTraceLimit")
	if gerr != nil {
		return gerr
	}
	if !limit.ToBoolean() {
		return err
	}
	if rerr := s.within(this, chain, func() error { return s.recapture(ex.Value()) }); rerr != nil {
		return rerr
	}
	return err
}

// recapture is ErrorCaptureStackTrace(e): e's stack taken again from here, under the header node
// renders.
func (s *state) recapture(e js.Value) error {
	if s.captureStackTrace.IsUndefined() {
		prim, err := Builtin.Primordials(s.r)
		if err != nil {
			return err
		}
		capture, err := prim.Get("ErrorCaptureStackTrace")
		if err != nil {
			return err
		}
		s.captureStackTrace = capture.Keep()
	}
	if _, err := s.captureStackTrace.Call(js.Value{}, e); err != nil {
		return err
	}
	return errors.Restack(s.r, e)
}

// mayRun is whether converting v to a primitive or a number can run the program's code or throw:
// an object, a Symbol or a BigInt.
func mayRun(v js.Value) bool { return v.IsObject() || v.IsSymbol() || v.IsBigInt() }

// toNumber is +v, in the frames of chain when that can run the program's code or throw.
func (s *state) toNumber(v, this js.Value, chain []bsite) (float64, error) {
	if !mayRun(v) {
		return v.ToNumber()
	}
	var n float64
	err := s.within(this, chain, func() (err error) {
		n, err = v.ToNumber()
		return err
	})
	return n, err
}

// toCompare is v as a relational comparison with a number sees it, in the frames of chain when that
// can run the program's code or throw: its ToNumeric, a BigInt compared by its value.
func (s *state) toCompare(v, this js.Value, chain []bsite) (float64, error) {
	if !mayRun(v) {
		return v.ToNumber()
	}
	var n float64
	err := s.within(this, chain, func() error {
		x, err := s.r.ToNumeric(v)
		if err != nil {
			return err
		}
		if x.IsBigInt() {
			n, _ = bigFloat(x)
			return nil
		}
		n, err = x.ToNumber()
		return err
	})
	return n, err
}

// subtrahend is v in `number - v`, in the frames of chain when that can run the program's code or
// throw: a BigInt cannot be mixed with the number.
func (s *state) subtrahend(v, this js.Value, chain []bsite) (float64, error) {
	if !mayRun(v) {
		return v.ToNumber()
	}
	var n float64
	err := s.within(this, chain, func() error {
		x, err := s.r.ToNumeric(v)
		if err != nil {
			return err
		}
		if x.IsBigInt() {
			return s.r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		n, err = x.ToNumber()
		return err
	})
	return n, err
}

// bigFloat is BigInt v's value as a float64, for a comparison with a number.
func bigFloat(v js.Value) (float64, big.Accuracy) {
	return new(big.Float).SetInt(v.ToBigInt()).Float64()
}

// encodingName is getEncodingOps's `encoding += ”`, in its frame called from chain when that can
// run the program's code or throw.
func (s *state) encodingName(enc, this js.Value, chain []bsite) (string, error) {
	if enc.IsString() {
		return enc.String(), nil
	}
	if !mayRun(enc) {
		return enc.ToString()
	}
	var name string
	err := s.within(this, append([]bsite{sGetEncodingOps}, chain...), func() error {
		p, err := s.r.ToPrimitive(enc)
		if err != nil {
			return err
		}
		name, err = p.ToString()
		return err
	})
	return name, err
}
