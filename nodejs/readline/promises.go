package readline

import (
	stderrors "errors"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/webidl"
)

// readline is the state of node's lib/internal/readline/promises.js Readline: the escapes its
// methods make wait in todo until commit() writes them to the stream, or are written on the next
// tick with autoCommit.
type readline struct {
	autoCommit bool
	todo       []string
}

func (*readline) LibObject() {}

var (
	streamSlot     = js.NewPrivate("Readline.stream")
	autoCommitSlot = js.NewPrivate("Readline.autoCommit")
)

type promisesMod struct {
	r          *js.Runtime
	process    js.Value
	isWritable js.Value // internal/streams/utils' isWritable, which node's module takes when it loads
}

// state is the instance's private state, or the TypeError V8 throws for reading #autoCommit (or
// writing #todo) of an object whose class did not declare it.
func (m *promisesMod) state(this js.Value, write bool) (*readline, error) {
	if s, ok := webidl.Data[*readline](m.r, this); ok {
		return s, nil
	}
	if this.IsNullish() {
		kind := "undefined"
		if this.IsNull() {
			kind = "null"
		}
		if write {
			return nil, m.r.ThrowTypeError("Cannot set properties of %s (setting '#todo')", kind)
		}
		return nil, m.r.ThrowTypeError("Cannot read properties of %s (reading '#autoCommit')", kind)
	}
	if write {
		return nil, m.r.ThrowTypeError("Cannot write private member #todo to an object whose class did not declare it")
	}
	return nil, m.r.ThrowTypeError("Cannot read private member #autoCommit from an object whose class did not declare it")
}

// queue is `if (this.#autoCommit) process.nextTick(() => this.#stream.write(data)); else
// this.#todo.push(data)`.
func (m *promisesMod) queue(this js.Value, data string) error {
	s, err := m.state(this, false)
	if err != nil {
		return err
	}
	if !s.autoCommit {
		s.todo = append(s.todo, data)
		return nil
	}
	receiver := this.Keep()
	job, err := m.r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) {
		stream, err := receiver.GetPrivate(streamSlot)
		if err != nil {
			return js.Value{}, err
		}
		return write(m.r, stream, "this[#stream].write", func() string { return data })
	})
	if err != nil {
		return err
	}
	return nextTick(m.r, m.process, job)
}

func (m *promisesMod) construct(call js.FunctionCall) (js.Value, error) {
	r := m.r
	if call.NewTarget.IsUndefined() {
		return js.Value{}, r.ThrowTypeError("Class constructor Readline cannot be invoked without 'new'")
	}
	stream, options := call.Argument(0), call.Argument(1)
	ok, err := m.isWritable.Call(js.Value{}, stream)
	if err != nil {
		return js.Value{}, err
	}
	if !ok.ToBoolean() {
		return js.Value{}, errors.ArgType(r, "stream", []string{"Writable"}, stream)
	}
	s := &readline{}
	if !options.IsNullish() {
		auto, err := options.Get("autoCommit")
		if err != nil {
			return js.Value{}, err
		}
		if !auto.IsNullish() {
			checked, err := options.Get("autoCommit")
			if err != nil {
				return js.Value{}, err
			}
			if err := errors.ValidateBoolean(r, checked, "options.autoCommit"); err != nil {
				return js.Value{}, err
			}
			stored, err := options.Get("autoCommit")
			if err != nil {
				return js.Value{}, err
			}
			s.autoCommit = stored.ToBoolean()
			if err := call.This.SetPrivate(autoCommitSlot, stored); err != nil {
				return js.Value{}, err
			}
		}
	}
	if err := call.This.SetPrivate(streamSlot, stream); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.SetHostData(call.This, s)
}

func (m *promisesMod) cursorTo(call js.FunctionCall) (js.Value, error) {
	x, y := call.Argument(0), call.Argument(1)
	if err := errors.ValidateInteger(m.r, x, "x"); err != nil {
		return js.Value{}, err
	}
	if !y.IsNullish() {
		if err := errors.ValidateInteger(m.r, y, "y"); err != nil {
			return js.Value{}, err
		}
	}
	data, err := cursorToData(m.r, x, y)
	if err != nil {
		return js.Value{}, err
	}
	return call.This, m.queue(call.This, data)
}

func (m *promisesMod) moveCursor(call js.FunctionCall) (js.Value, error) {
	dx, dy := call.Argument(0), call.Argument(1)
	if !dx.ToBoolean() && !dy.ToBoolean() {
		return call.This, nil
	}
	if err := errors.ValidateInteger(m.r, dx, "dx"); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateInteger(m.r, dy, "dy"); err != nil {
		return js.Value{}, err
	}
	data, err := moveCursorData(m.r, dx, dy)
	if err != nil {
		return js.Value{}, err
	}
	return call.This, m.queue(call.This, data)
}

func (m *promisesMod) clearLine(call js.FunctionCall) (js.Value, error) {
	dir := call.Argument(0)
	if err := errors.ValidateIntegerIn(m.r, dir, "dir", -1, 1); err != nil {
		return js.Value{}, err
	}
	data, err := clearLineData(m.r, dir)
	if err != nil {
		return js.Value{}, err
	}
	return call.This, m.queue(call.This, data)
}

func (m *promisesMod) clearScreenDown(call js.FunctionCall) (js.Value, error) {
	return call.This, m.queue(call.This, clearScreenDown)
}

// commit is `new Promise((resolve) => { this.#stream.write(this.#todo.join(”), resolve); this.#todo
// = [] })`: the stream's write callback resolves the promise with whatever it is called with.
func (m *promisesMod) commit(call js.FunctionCall) (js.Value, error) {
	r := m.r
	promise, resolve, reject, err := r.NewPromise()
	if err != nil {
		return js.Value{}, err
	}
	if !call.This.HasPrivate(streamSlot) {
		message := "Cannot read private member #stream from an object whose class did not declare it"
		switch {
		case call.This.IsUndefined():
			message = "Cannot read properties of undefined (reading '#stream')"
		case call.This.IsNull():
			message = "Cannot read properties of null (reading '#stream')"
		}
		e, err := r.NewError("TypeError", message)
		if err != nil {
			return js.Value{}, err
		}
		return promise, reject(e)
	}
	s, err := m.state(call.This, false)
	if err != nil {
		return js.Value{}, err
	}
	stream, err := call.This.GetPrivate(streamSlot)
	if err != nil {
		return js.Value{}, err
	}
	done, err := r.NewMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, resolve(c.Argument(0))
	})
	if err != nil {
		return js.Value{}, err
	}
	_, err = write(r, stream, "this[#stream].write", func() string { return strings.Join(s.todo, "") }, done)
	var exc *js.Exception
	if stderrors.As(err, &exc) {
		return promise, reject(exc.Value())
	}
	if err != nil {
		return js.Value{}, err
	}
	s.todo = nil
	return promise, nil
}

func (m *promisesMod) rollback(call js.FunctionCall) (js.Value, error) {
	s, err := m.state(call.This, true)
	if err != nil {
		return js.Value{}, err
	}
	s.todo = nil
	return call.This, nil
}

func loadPromises(r *js.Runtime, module js.Value) error {
	process, err := loadProcess(r)
	if err != nil {
		return err
	}
	utils, err := builtin.Require(r, "internal/streams/utils")
	if err != nil {
		return err
	}
	isWritable, err := utils.Get("isWritable")
	if err != nil {
		return err
	}
	m := &promisesMod{r: r, process: process, isWritable: isWritable.Keep()}
	ctor, err := r.NewScopedConstructor("Readline", m.construct)
	if err != nil {
		return err
	}
	one, err := r.ToValue(1)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", one, false, false, true); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("prototype", proto, false, false, false); err != nil {
		return err
	}
	for _, f := range []struct {
		name   string
		length int
		fn     js.Func
	}{
		{"cursorTo", 1, m.cursorTo},
		{"moveCursor", 2, m.moveCursor},
		{"clearLine", 1, m.clearLine},
		{"clearScreenDown", 0, m.clearScreenDown},
		{"commit", 0, m.commit},
		{"rollback", 0, m.rollback},
	} {
		newMethod := r.NewScopedMethod
		if f.name == "commit" { // its promise's resolver outlives the call
			newMethod = r.NewMethod
		}
		fn, err := newMethod(f.name, f.length, f.fn)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(f.name, fn, true, false, true); err != nil {
			return err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	if err := exports.Set("Readline", ctor); err != nil {
		return err
	}
	return module.Set("exports", exports)
}

func init() { builtin.RegisterInternal("internal/readline/promises", loadPromises) }
