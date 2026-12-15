package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/events"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// legacy is node's lib/internal/streams/legacy.js: Stream, the EventEmitter every stream class
// extends, with the old pipe; and prependListener.
type legacy struct {
	r    *js.Runtime
	u    *utils
	ee   js.Value
	pipe [pipeSlots]*js.FunctionTemplate
}

func (l *legacy) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	f, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(o, args...)
}

func (l *legacy) str(s string) js.Value { return l.u.name(s) }

func (l *legacy) on(o js.Value, event string, fn js.Value) error {
	_, err := l.invoke(o, "on", l.str(event), fn)
	return err
}

func (l *legacy) prependListener(emitter js.Value, event, fn js.Value) (js.Value, error) {
	prepend, err := emitter.Get("prependListener")
	if err != nil {
		return js.Value{}, err
	}
	if prepend.IsFunction() {
		return prepend.Call(emitter, event, fn)
	}
	events, err := emitter.Get("_events")
	if err != nil {
		return js.Value{}, err
	}
	var cur js.Value
	if events.ToBoolean() {
		if cur, err = events.GetKey(event); err != nil {
			return js.Value{}, err
		}
	}
	switch {
	case !cur.ToBoolean():
		return l.invoke(emitter, "on", event, fn)
	case cur.IsArray():
		return l.invoke(cur, "unshift", fn)
	}
	list, err := l.r.NewArray(fn, cur)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, events.SetKey(event, list)
}

// pipe's listeners share one state array, their closure data.
const (
	pSource = iota
	pDest
	pOndata
	pOndrain
	pOnend
	pOnclose
	pOnerror
	pCleanup
	pDidOnEnd
	pipeSlots
)

func at(state js.Value, i int) (js.Value, error) { return state.GetIndex(int64(i)) }

// pipeListener is the template of a pipe listener: fn gets the state's source and dest.
func (l *legacy) pipeListener(name string, fn func(c js.FunctionCall, source, dest js.Value) error) (*js.FunctionTemplate, error) {
	return l.r.NewFunctionTemplate(name, 0, func(c js.FunctionCall) (js.Value, error) {
		source, err := at(c.Data, pSource)
		if err != nil {
			return js.Value{}, err
		}
		dest, err := at(c.Data, pDest)
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, fn(c, source, dest)
	})
}

// first reports whether state[slot] was falsy, setting it true: once semantics kept in the arena.
func first(state js.Value, slot int) (bool, error) {
	done, err := at(state, slot)
	if err != nil || done.ToBoolean() {
		return false, err
	}
	t, err := state.Runtime().ToValue(true)
	if err != nil {
		return false, err
	}
	return true, state.SetIndex(int64(slot), t)
}

// pipeTemplates makes the templates of pipe's listeners.
func (l *legacy) pipeTemplates() error {
	for _, x := range []struct {
		slot int
		name string
		fn   func(c js.FunctionCall, source, dest js.Value) error
	}{
		{pOndata, "ondata", func(c js.FunctionCall, source, dest js.Value) error {
			writable, err := dest.Get("writable")
			if err != nil || !writable.ToBoolean() {
				return err
			}
			ok, err := l.invoke(dest, "write", c.Argument(0))
			if err != nil || !(ok.IsBool() && !ok.ToBoolean()) {
				return err
			}
			pause, err := source.Get("pause")
			if err != nil || !pause.ToBoolean() {
				return err
			}
			_, err = l.invoke(source, "pause")
			return err
		}},
		{pOndrain, "ondrain", func(_ js.FunctionCall, source, _ js.Value) error {
			readable, err := source.Get("readable")
			if err != nil || !readable.ToBoolean() {
				return err
			}
			resume, err := source.Get("resume")
			if err != nil || !resume.ToBoolean() {
				return err
			}
			_, err = l.invoke(source, "resume")
			return err
		}},
		{pOnend, "onend", func(c js.FunctionCall, _, dest js.Value) error {
			if first, err := first(c.Data, pDidOnEnd); err != nil || !first {
				return err
			}
			_, err := l.invoke(dest, "end")
			return err
		}},
		{pOnclose, "onclose", func(c js.FunctionCall, _, dest js.Value) error {
			if first, err := first(c.Data, pDidOnEnd); err != nil || !first {
				return err
			}
			destroy, err := dest.Get("destroy")
			if err != nil || !destroy.IsFunction() {
				return err
			}
			_, err = destroy.Call(dest)
			return err
		}},
		{pOnerror, "onerror", func(c js.FunctionCall, _, _ js.Value) error {
			cleanup, err := at(c.Data, pCleanup)
			if err != nil {
				return err
			}
			if _, err := cleanup.Call(js.Value{}); err != nil {
				return err
			}
			n, err := l.invoke(l.ee, "listenerCount", c.This, l.str("error"))
			if err != nil {
				return err
			}
			if f, _ := n.ToNumber(); f == 0 {
				_, err = l.invoke(c.This, "emit", l.str("error"), c.Argument(0))
			}
			return err
		}},
		{pCleanup, "cleanup", func(c js.FunctionCall, source, dest js.Value) error {
			for _, x := range []struct {
				o     js.Value
				event string
				slot  int
			}{
				{source, "data", pOndata}, {dest, "drain", pOndrain}, {source, "end", pOnend}, {source, "close", pOnclose},
				{source, "error", pOnerror}, {dest, "error", pOnerror}, {source, "end", pCleanup}, {source, "close", pCleanup},
				{dest, "close", pCleanup},
			} {
				f, err := at(c.Data, x.slot)
				if err != nil {
					return err
				}
				if _, err := l.invoke(x.o, "removeListener", l.str(x.event), f); err != nil {
					return err
				}
			}
			return nil
		}},
	} {
		t, err := l.pipeListener(x.name, x.fn)
		if err != nil {
			return err
		}
		l.pipe[x.slot] = t
	}
	return nil
}

func (l *legacy) pipeMethod(c js.FunctionCall) (js.Value, error) {
	source, dest, options := c.This, c.Argument(0), c.Argument(1)
	slots := make([]js.Value, pipeSlots)
	slots[pSource], slots[pDest] = source, dest
	state, err := l.r.NewArray(slots...)
	if err != nil {
		return js.Value{}, err
	}
	fns := make([]js.Value, pipeSlots)
	for slot, t := range l.pipe {
		if t == nil {
			continue
		}
		if fns[slot], err = t.New(state); err != nil {
			return js.Value{}, err
		}
		if err := state.SetIndex(int64(slot), fns[slot]); err != nil {
			return js.Value{}, err
		}
	}
	if err := l.on(source, "data", fns[pOndata]); err != nil {
		return js.Value{}, err
	}
	if err := l.on(dest, "drain", fns[pOndrain]); err != nil {
		return js.Value{}, err
	}
	isStdio, err := dest.Get("_isStdio")
	if err != nil {
		return js.Value{}, err
	}
	endOpt := true
	if options.ToBoolean() {
		end, err := options.Get("end")
		if err != nil {
			return js.Value{}, err
		}
		endOpt = !(end.IsBool() && !end.ToBoolean())
	}
	if !isStdio.ToBoolean() && endOpt {
		if err := l.on(source, "end", fns[pOnend]); err != nil {
			return js.Value{}, err
		}
		if err := l.on(source, "close", fns[pOnclose]); err != nil {
			return js.Value{}, err
		}
	}
	for _, o := range []js.Value{source, dest} {
		if _, err := l.prependListener(o, l.str("error"), fns[pOnerror]); err != nil {
			return js.Value{}, err
		}
	}
	for _, x := range []struct {
		o     js.Value
		event string
	}{{source, "end"}, {source, "close"}, {dest, "close"}} {
		if err := l.on(x.o, x.event, fns[pCleanup]); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := l.invoke(dest, "emit", l.str("pipe"), source); err != nil {
		return js.Value{}, err
	}
	return dest, nil
}

func (l *legacy) eventNames(c js.FunctionCall) (js.Value, error) {
	events, err := c.This.Get("_events")
	if err != nil {
		return js.Value{}, err
	}
	keys, err := events.OwnPropertyNames(0, false)
	if err != nil {
		return js.Value{}, err
	}
	var names []js.Value
	for _, k := range keys {
		v, err := events.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		if v.IsFunction() {
			names = append(names, k)
			continue
		}
		if v.IsArray() {
			n, err := v.Get("length")
			if err != nil {
				return js.Value{}, err
			}
			if f, _ := n.ToNumber(); f > 0 {
				names = append(names, k)
			}
		}
	}
	return l.r.NewArray(names...)
}

func loadLegacy(r *js.Runtime, module js.Value) error {
	eeCtor, err := require.Require(r, "events")
	if err != nil {
		return err
	}
	u, err := utilsOf(r)
	if err != nil {
		return err
	}
	l := &legacy{r: r, u: u, ee: eeCtor.Keep()}
	ee := hostFn{v: l.ee}
	ee.fn, _ = events.Method(r, l.ee)
	body := func(c js.FunctionCall) (js.Value, error) {
		_, err := ee.call(l.ee, c.This, c.Argument(0))
		return js.Value{}, err
	}
	stream, err := r.NewScopedConstructor("Stream", body)
	if err != nil {
		return err
	}
	u.stream = hostFn{v: stream.Keep(), fn: body}
	one, err := r.ToValue(1)
	if err != nil {
		return err
	}
	if err := stream.DefineDataProperty("length", one, false, false, true); err != nil {
		return err
	}
	proto, err := stream.Get("prototype")
	if err != nil {
		return err
	}
	eeProto, err := l.ee.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(eeProto); err != nil {
		return err
	}
	if err := stream.SetPrototype(l.ee); err != nil {
		return err
	}
	if err := l.pipeTemplates(); err != nil {
		return err
	}
	pipe, err := goutil.ScopedFunction(r, "", 2, l.pipeMethod)
	if err != nil {
		return err
	}
	if err := proto.Set("pipe", pipe); err != nil {
		return err
	}
	eventNames, err := goutil.ScopedFunction(r, "eventNames", 0, l.eventNames)
	if err != nil {
		return err
	}
	if err := proto.Set("eventNames", eventNames); err != nil {
		return err
	}
	prepend, err := goutil.ScopedFunction(r, "prependListener", 3, func(c js.FunctionCall) (js.Value, error) {
		return l.prependListener(c.Argument(0), c.Argument(1), c.Argument(2))
	})
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("Stream", stream); err != nil {
		return err
	}
	if err := exports.Set("prependListener", prepend); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/streams/legacy", loadLegacy) }
