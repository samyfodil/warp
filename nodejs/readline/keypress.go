package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() {
	builtin.RegisterInternal("internal/readline/emitKeypressEvents", loadKeypress)
}

const escapeCodeTimeout = 500 // GNU readline's keyseq-timeout

// keypressState is internal/readline/emitKeypressEvents': what it requires, its symbols, and its
// function.
type keypressState struct {
	f                                 *goutil.Frames
	kSawKeyPress, stringDecoder       js.Value
	clearTimeout, setTimeout          js.Value
	safeStringIterator                js.Value
	keypressDecoder, escapeDecoder    js.Value
	emitKeypressEvents                js.Value
	onDataT, onNewListenerT, triggerT *js.FunctionTemplate
}

func loadKeypress(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	k := &keypressState{f: goutil.NewFrames(r, keypressScript)}
	l.kp = k
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	v, err := p.Get("SafeStringIterator")
	if err := keep(&k.safeStringIterator, v, err); err != nil {
		return err
	}
	if _, err := builtin.Require(r, "internal/readline/utils"); err != nil {
		return err
	}
	iface, err := builtin.Require(r, "internal/readline/interface")
	if err != nil {
		return err
	}
	v, err = l.Get(iface, "kSawKeyPress")
	if err := keep(&k.kSawKeyPress, v, err); err != nil {
		return err
	}
	timers, err := builtin.Require(r, "timers")
	if err != nil {
		return err
	}
	for _, t := range []struct {
		dst  *js.Value
		name string
	}{{&k.clearTimeout, "clearTimeout"}, {&k.setTimeout, "setTimeout"}} {
		v, err := l.Get(timers, t.name)
		if err := keep(t.dst, v, err); err != nil {
			return err
		}
	}
	decoder, err := builtin.Require(r, "string_decoder")
	if err != nil {
		return err
	}
	v, err = l.Get(decoder, "StringDecoder")
	if err := keep(&k.stringDecoder, v, err); err != nil {
		return err
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{{&k.keypressDecoder, "keypress-decoder"}, {&k.escapeDecoder, "escape-decoder"}} {
		v, err := r.NewSymbol(s.desc)
		if err := keep(s.dst, v, err); err != nil {
			return err
		}
	}
	v, err = l.Function("emitKeypressEvents", 1, l.emitKeypressEvents)
	if err := keep(&k.emitKeypressEvents, v, err); err != nil {
		return err
	}
	return module.Set("exports", k.emitKeypressEvents)
}

// emitKeypressEvents is emitKeypressEvents(stream, iface = {}): it makes stream emit 'keypress' for
// each key its data holds while it has keypress listeners.
func (l *rlLib) emitKeypressEvents(c js.FunctionCall) (js.Value, error) {
	r, k := l.R, l.kp
	stream, iface := c.Argument(0), c.Argument(1)
	const name = "emitKeypressEvents"
	return js.Value{}, k.f.Method(name, 35, 13, c.This, k.emitKeypressEvents, func() error {
		if iface.IsUndefined() {
			var err error
			if iface, err = r.NewObject(); err != nil {
				return err
			}
		}
		set, err := goutil.Get(r, stream, k.keypressDecoder)
		if err != nil || set.ToBoolean() {
			return err
		}
		k.f.At(name, 37, 30)
		decoder, err := r.Construct(k.stringDecoder, k.stringDecoder, l.Key("utf8"))
		if err != nil {
			return err
		}
		k.f.At(name, 37, 28)
		if err := goutil.Set(r, stream, k.keypressDecoder, decoder); err != nil {
			return err
		}
		k.f.At(name, 39, 28)
		gen, err := l.emitKeysFn(js.FunctionCall{Arguments: []js.Value{stream}})
		if err != nil {
			return err
		}
		k.f.At(name, 39, 26)
		if err := goutil.Set(r, stream, k.escapeDecoder, gen); err != nil {
			return err
		}
		if err := l.startDecoder(stream, name, 40, 9); err != nil {
			return err
		}
		k.f.At(name, 43, 11)
		timeout, err := goutil.Get(r, iface, l.Key("escapeCodeTimeout"))
		if err != nil {
			return err
		}
		if timeout.IsUndefined() {
			timeout = r.Number(escapeCodeTimeout)
		}
		scope, err := l.Scope("stream", stream, "iface", iface, "escapeCodeTimeout", timeout)
		if err != nil {
			return err
		}
		trigger, err := l.Closure(&k.triggerT, "triggerEscape", 0, l.triggerEscape, scope, false)
		if err != nil {
			return err
		}
		onData, err := l.Closure(&k.onDataT, "onData", 1, l.keypressOnData, scope, true)
		if err != nil {
			return err
		}
		onNewListener, err := l.Closure(&k.onNewListenerT, "onNewListener", 1, l.keypressOnNewListener, scope, true)
		if err != nil {
			return err
		}
		for _, p := range []struct {
			name string
			v    js.Value
		}{{"triggerEscape", trigger}, {"onData", onData}, {"onNewListener", onNewListener}} {
			if err := l.Define(scope, p.name, p.v); err != nil {
				return err
			}
		}
		k.f.At(name, 92, 14)
		watched, err := l.keypressListeners(stream)
		if err != nil {
			return err
		}
		if watched {
			k.f.At(name, 93, 12)
			_, err = l.Invoke(stream, "on", "stream.on", l.Key("data"), onData)
		} else {
			k.f.At(name, 95, 12)
			_, err = l.Invoke(stream, "on", "stream.on", l.Key("newListener"), onNewListener)
		}
		return err
	})
}

// startDecoder is stream[ESCAPE_DECODER].next() at line, its [ at col, which runs a new generator to
// its first yield.
func (l *rlLib) startDecoder(stream js.Value, name string, line, col int) error {
	k := l.kp
	k.f.At(name, line, col)
	gen, err := goutil.Get(l.R, stream, k.escapeDecoder)
	if err != nil {
		return err
	}
	k.f.At(name, line, col+17)
	_, err = l.Invoke(gen, "next", "stream[ESCAPE_DECODER].next")
	return err
}

// keypressListeners is stream.listenerCount('keypress') > 0.
func (l *rlLib) keypressListeners(stream js.Value) (bool, error) {
	n, err := l.Invoke(stream, "listenerCount", "stream.listenerCount", l.Key("keypress"))
	if err != nil {
		return false, err
	}
	return l.R.GreaterThan(n, l.R.Number(0))
}

// triggerEscape is the escape key's timeout: stream[ESCAPE_DECODER].next of the empty string.
func (l *rlLib) triggerEscape(c js.FunctionCall) (out js.Value, err error) {
	k := l.kp
	stream := goutil.Scoped(c.Data, "stream")
	return out, k.f.Method("triggerEscape", 42, 37, c.This, js.Value{}, func() error {
		gen, err := goutil.Get(l.R, stream, k.escapeDecoder)
		if err != nil {
			return err
		}
		k.f.At("triggerEscape", 42, 54)
		out, err = l.Invoke(gen, "next", "stream[ESCAPE_DECODER].next", l.Key(""))
		return err
	})
}

// keypressOnData is onData(input), the stream's 'data' listener while it has keypress listeners.
func (l *rlLib) keypressOnData(c js.FunctionCall) (js.Value, error) {
	r, k := l.R, l.kp
	scope := c.Data
	stream, iface := goutil.Scoped(scope, "stream"), goutil.Scoped(scope, "iface")
	const name = "onData"
	return js.Value{}, k.f.Method(name, 47, 16, c.This, js.Value{}, func() error {
		watched, err := l.keypressListeners(stream)
		if err != nil {
			return err
		}
		if !watched {
			k.f.At(name, 80, 14)
			if _, err := l.Invoke(stream, "removeListener", "stream.removeListener", l.Key("data"), goutil.Scoped(scope, "onData")); err != nil {
				return err
			}
			k.f.At(name, 81, 14)
			_, err := l.Invoke(stream, "on", "stream.on", l.Key("newListener"), goutil.Scoped(scope, "onNewListener"))
			return err
		}
		k.f.At(name, 48, 28)
		decoder, err := goutil.Get(r, stream, k.keypressDecoder)
		if err != nil {
			return err
		}
		k.f.At(name, 48, 47)
		str, err := l.Invoke(decoder, "write", "stream[KEYPRESS_DECODER].write", c.Argument(0))
		if err != nil || !str.ToBoolean() {
			return err
		}
		k.f.At(name, 50, 9)
		if _, err := r.Call(k.clearTimeout, js.Value{}, goutil.Scoped(scope, "timeoutId")); err != nil {
			return err
		}
		k.f.At(name, 53, 31)
		n, err := l.charLengthAtOf(js.Value{}, str, r.Number(0))
		if err != nil {
			return err
		}
		k.f.At(name, 53, 66)
		length, err := l.Get(str, "length")
		if err != nil {
			return err
		}
		k.f.At(name, 53, 29)
		saw := length.IsNumber() && length.StrictEquals(r.Number(float64(n)))
		if err := goutil.Set(r, iface, k.kSawKeyPress, r.Bool(saw)); err != nil {
			return err
		}
		k.f.At(name, 54, 35)
		if err := l.Set(iface, "isCompletionEnabled", r.Bool(false)); err != nil {
			return err
		}
		k.f.At(name, 57, 33)
		chars, err := l.characters(str)
		if err != nil {
			return err
		}
		total := 0
		for {
			ch, ok, err := chars()
			if err != nil || !ok {
				return err
			}
			chLen, err := l.Get(ch, "length")
			if err != nil {
				return err
			}
			f, err := chLen.ToNumber()
			if err != nil {
				return err
			}
			total += int(f)
			k.f.At(name, 59, 33)
			last, err := l.lengthIs(str, total)
			if err != nil {
				return err
			}
			if last {
				k.f.At(name, 60, 39)
				if err := l.Set(iface, "isCompletionEnabled", r.Bool(true)); err != nil {
					return err
				}
			}
			if err := l.decodeCharacter(scope, stream, ch, total, str); err != nil {
				return err
			}
		}
	})
}

// decodeCharacter is the try of onData's loop: the character for the generator, the escape key's
// timeout after an escape that ends the chunk, and a new generator when the old one threw.
func (l *rlLib) decodeCharacter(scope, stream, ch js.Value, total int, str js.Value) error {
	r, k := l.R, l.kp
	const name = "onData"
	err := func() error {
		k.f.At(name, 64, 19)
		gen, err := goutil.Get(r, stream, k.escapeDecoder)
		if err != nil {
			return err
		}
		k.f.At(name, 64, 36)
		if _, err := l.Invoke(gen, "next", "stream[ESCAPE_DECODER].next", ch); err != nil {
			return err
		}
		k.f.At(name, 66, 35)
		last, err := l.lengthIs(str, total)
		if err != nil || !last || !(ch.IsString() && ch.StrictEquals(l.Key(kEscape))) {
			return err
		}
		k.f.At(name, 67, 27)
		id, err := r.Call(k.setTimeout, js.Value{}, goutil.Scoped(scope, "triggerEscape"), goutil.Scoped(scope, "escapeCodeTimeout"))
		if err != nil {
			return err
		}
		return scope.Set("timeoutId", id)
	}()
	if _, thrown := goutil.Thrown(err); !thrown {
		return err
	}
	k.f.At(name, 72, 38)
	gen, err2 := l.emitKeysFn(js.FunctionCall{Arguments: []js.Value{stream}})
	if err2 != nil {
		return err2
	}
	k.f.At(name, 72, 36)
	if err2 := goutil.Set(r, stream, k.escapeDecoder, gen); err2 != nil {
		return err2
	}
	if err2 := l.startDecoder(stream, name, 73, 19); err2 != nil {
		return err2
	}
	return err
}

// lengthIs is length === string.length.
func (l *rlLib) lengthIs(str js.Value, length int) (bool, error) {
	n, err := l.Get(str, "length")
	return err == nil && n.IsNumber() && n.StrictEquals(l.R.Number(float64(length))), err
}

// characters iterates new SafeStringIterator(str): str's code points, a lone surrogate as one.
func (l *rlLib) characters(str js.Value) (func() (js.Value, bool, error), error) {
	r := l.R
	if !str.IsString() {
		it, err := r.Construct(l.kp.safeStringIterator, l.kp.safeStringIterator, str)
		if err != nil {
			return nil, err
		}
		return func() (js.Value, bool, error) {
			res, err := l.Invoke(it, "next", "it.next")
			if err != nil {
				return js.Value{}, false, err
			}
			done, err := res.Get("done")
			if err != nil || done.ToBoolean() {
				return js.Value{}, false, err
			}
			v, err := res.Get("value")
			return v, err == nil, err
		}, nil
	}
	units, err := str.AppendUnits(nil)
	if err != nil {
		return nil, err
	}
	i := 0
	return func() (js.Value, bool, error) {
		if i >= len(units) {
			return js.Value{}, false, nil
		}
		j := i + 1
		if u := units[i]; u >= 0xd800 && u <= 0xdbff && j < len(units) && units[j] >= 0xdc00 && units[j] <= 0xdfff {
			j++
		}
		v, err := r.StringFromUnits(units[i:j])
		i = j
		return v, err == nil, err
	}, nil
}

// keypressOnNewListener is onNewListener(event): the first keypress listener starts the data.
func (l *rlLib) keypressOnNewListener(c js.FunctionCall) (js.Value, error) {
	k := l.kp
	scope := c.Data
	stream := goutil.Scoped(scope, "stream")
	event := c.Argument(0)
	if !(event.IsString() && event.StrictEquals(l.Key("keypress"))) {
		return js.Value{}, nil
	}
	const name = "onNewListener"
	return js.Value{}, k.f.Method(name, 87, 14, c.This, js.Value{}, func() error {
		if _, err := l.Invoke(stream, "on", "stream.on", l.Key("data"), goutil.Scoped(scope, "onData")); err != nil {
			return err
		}
		k.f.At(name, 88, 14)
		_, err := l.Invoke(stream, "removeListener", "stream.removeListener", l.Key("newListener"), goutil.Scoped(scope, "onNewListener"))
		return err
	})
}
