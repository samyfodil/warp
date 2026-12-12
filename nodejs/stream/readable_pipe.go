package stream

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// Slots of a Readable.prototype.pipe call's state array, shared by its listeners.
const (
	rpSrc = iota
	rpDest
	rpOnunpipe
	rpOnend
	rpUnpipe
	rpOndata
	rpOnerror
	rpOnclose
	rpOnfinish
	rpOndrain
	rpCleanedUp
	rpSlots
)

// Slots of a Readable.prototype.wrap call's state array.
const (
	wThis = iota
	wStream
	wPaused
	wSlots
)

func (m *readableMod) pipeTemplates() error {
	r := m.r
	for _, x := range []struct {
		slot int
		name string
		site js.FrameSite // its frame at its first call that reaches JS; none for unpipe, which makes its own
		fn   func(c js.FunctionCall, state, src, dest js.Value) error
	}{
		{rpOnunpipe, "onunpipe", m.fr.onunpipe, func(c js.FunctionCall, state, src, _ js.Value) error {
			if m.dbg.On() {
				if err := m.debug("onunpipe"); err != nil {
					return err
				}
			}
			info := c.Argument(1)
			if !c.Argument(0).StrictEquals(src) || !info.ToBoolean() {
				return nil
			}
			hasUnpiped, err := info.Get("hasUnpiped")
			if err != nil || !hasUnpiped.IsBool() || hasUnpiped.ToBoolean() {
				return err
			}
			if err := info.Set("hasUnpiped", r.Bool(true)); err != nil {
				return err
			}
			return m.pipeCleanup(state, src)
		}},
		{rpOnend, "onend", m.fr.onend, func(_ js.FunctionCall, _, _, dest js.Value) error {
			if m.dbg.On() {
				if err := m.debug("onend"); err != nil {
					return err
				}
			}
			_, err := m.invoke(dest, "end")
			return err
		}},
		{rpUnpipe, "unpipe", js.FrameSite{}, func(c js.FunctionCall, _, src, dest js.Value) error {
			return m.pipeUnpipe(c.This, src, dest)
		}},
		{rpOndata, "ondata", m.fr.ondata, func(c js.FunctionCall, state, src, dest js.Value) error {
			if m.dbg.On() {
				if err := m.debug("ondata"); err != nil {
					return err
				}
			}
			ret, err := m.invoke(dest, "write", c.Argument(0))
			if err != nil {
				return err
			}
			if m.dbg.On() {
				if err := m.debug("dest.write", ret); err != nil {
					return err
				}
			}
			if !ret.IsBool() || ret.ToBoolean() {
				return nil
			}
			r.MoveFrame(m.fr.ondataPause)
			return m.pipePause(state, src, dest)
		}},
		{rpOnerror, "onerror", m.fr.onerrorUnpipe, func(c js.FunctionCall, state, src, dest js.Value) error {
			er := c.Argument(0)
			if m.dbg.On() {
				if err := m.debug("onerror", er); err != nil {
					return err
				}
			}
			if err := m.pipeUnpipe(js.Value{}, src, dest); err != nil {
				return err
			}
			if _, err := m.invoke(dest, "removeListener", m.str("error"), at0(state, rpOnerror)); err != nil {
				return err
			}
			n, err := m.invoke(dest, "listenerCount", m.str("error"))
			if err != nil {
				return err
			}
			if f, _ := n.ToNumber(); f != 0 {
				return nil
			}
			s, err := dest.Get("_writableState")
			if err != nil {
				return err
			}
			if !s.ToBoolean() {
				if s, err = dest.Get("_readableState"); err != nil {
					return err
				}
			}
			if s.ToBoolean() {
				emitted, err := s.Get("errorEmitted")
				if err != nil {
					return err
				}
				if !emitted.ToBoolean() {
					r.MoveFrame(m.fr.onerrorDestroy)
					return m.d.errorOrDestroy(dest, er, false)
				}
			}
			r.MoveFrame(m.fr.onerrorEmit)
			return m.emit(dest, "error", er)
		}},
		{rpOnclose, "onclose", m.fr.onclose, func(_ js.FunctionCall, state, src, dest js.Value) error {
			if _, err := m.invoke(dest, "removeListener", m.str("finish"), at0(state, rpOnfinish)); err != nil {
				return err
			}
			return m.pipeUnpipe(js.Value{}, src, dest)
		}},
		{rpOnfinish, "onfinish", m.fr.onfinish, func(_ js.FunctionCall, state, src, dest js.Value) error {
			if m.dbg.On() {
				if err := m.debug("onfinish"); err != nil {
					return err
				}
			}
			if _, err := m.invoke(dest, "removeListener", m.str("close"), at0(state, rpOnclose)); err != nil {
				return err
			}
			return m.pipeUnpipe(js.Value{}, src, dest)
		}},
	} {
		site, fn := x.site, x.fn
		t, err := r.NewFunctionTemplate(x.name, 0, func(c js.FunctionCall) (js.Value, error) {
			state := c.Data
			src, dest := at0(state, rpSrc), at0(state, rpDest)
			if site == (js.FrameSite{}) {
				return js.Value{}, fn(c, state, src, dest)
			}
			return js.Value{}, r.InFrame(site, c.This, func() error { return fn(c, state, src, dest) })
		})
		if err != nil {
			return err
		}
		m.pipeT[x.slot] = t
	}
	var err error
	m.pipeDrain, err = r.NewFunctionTemplate("pipeOnDrainFunctionResult", 0, func(c js.FunctionCall) (js.Value, error) {
		return js.Value{}, r.InFrame(m.fr.drainResume, c.This, func() error { return m.pipeOnDrain(at0(c.Data, 0), at0(c.Data, 1)) })
	})
	return err
}

// at0 is state[i], undefined when it cannot be read.
func at0(state js.Value, i int) js.Value {
	x, _ := at(state, i)
	return x
}

// pipeUnpipe is pipe's unpipe(): src.unpipe(dest), called on this.
func (m *readableMod) pipeUnpipe(this, src, dest js.Value) error {
	if m.dbg.On() {
		if err := m.debug("unpipe"); err != nil {
			return err
		}
	}
	return m.r.InFrame(m.fr.unpipe, this, func() error {
		_, err := m.invoke(src, "unpipe", dest)
		return err
	})
}

func (m *readableMod) pipeCleanup(state, src js.Value) error {
	if m.dbg.On() {
		if err := m.debug("cleanup"); err != nil {
			return err
		}
	}
	dest := at0(state, rpDest)
	ondrain := at0(state, rpOndrain)
	for _, l := range []struct {
		on    js.Value
		event string
		slot  int
	}{
		{dest, "close", rpOnclose}, {dest, "finish", rpOnfinish}, {dest, "drain", rpOndrain},
		{dest, "error", rpOnerror}, {dest, "unpipe", rpOnunpipe}, {src, "end", rpOnend},
		{src, "end", rpUnpipe}, {src, "data", rpOndata},
	} {
		if l.slot == rpOndrain && !ondrain.ToBoolean() {
			continue
		}
		if _, err := m.invoke(l.on, "removeListener", m.str(l.event), at0(state, l.slot)); err != nil {
			return err
		}
	}
	if err := state.SetIndex(rpCleanedUp, m.r.Bool(true)); err != nil {
		return err
	}
	if !ondrain.ToBoolean() {
		return nil
	}
	v, err := m.state(src)
	if err != nil {
		return err
	}
	if !m.awaitDrain(v).ToBoolean() {
		return nil
	}
	ws, err := dest.Get("_writableState")
	if err != nil {
		return err
	}
	if ws.ToBoolean() {
		need, err := ws.Get("needDrain")
		if err != nil || !need.ToBoolean() {
			return err
		}
	}
	_, err = ondrain.Call(js.Value{})
	return err
}

func (m *readableMod) awaitDrain(v rs) js.Value {
	if !m.own(v.s) {
		x, _ := v.s.Get("awaitDrainWriters")
		return x
	}
	return v.field(rfAwaitDrain)
}

func (m *readableMod) pipePause(state, src, dest js.Value) error {
	v, err := m.state(src)
	if err != nil {
		return err
	}
	if !at0(state, rpCleanedUp).ToBoolean() {
		pipes := v.field(rfPipes)
		n, err := pipes.Length()
		if err != nil {
			return err
		}
		switch {
		case n == 1 && at0(pipes, 0).StrictEquals(dest):
			if m.dbg.On() {
				if err := m.debug("false write response, pause", m.num(0)); err != nil {
					return err
				}
			}
			if err := v.setField(rfAwaitDrain, dest); err != nil {
				return err
			}
			v.off(rMultiAwaitDrain)
		case n > 1:
			has, err := m.invoke(pipes, "includes", dest)
			if err != nil {
				return err
			}
			if has.ToBoolean() {
				if m.dbg.On() {
					size, err := v.field(rfAwaitDrain).Get("size")
					if err != nil {
						return err
					}
					if err := m.debug("false write response, pause", size); err != nil {
						return err
					}
				}
				if _, err := m.invoke(v.field(rfAwaitDrain), "add", dest); err != nil {
					return err
				}
			}
		}
		if err := m.r.InFrame(m.fr.pipePause, js.Value{}, func() error {
			_, err := m.invoke(src, "pause")
			return err
		}); err != nil {
			return err
		}
	}
	if at0(state, rpOndrain).ToBoolean() {
		return nil
	}
	data, err := m.r.NewArray(src, dest)
	if err != nil {
		return err
	}
	ondrain, err := m.pipeDrain.New(data)
	if err != nil {
		return err
	}
	if err := state.SetIndex(rpOndrain, ondrain); err != nil {
		return err
	}
	_, err = m.invoke(dest, "on", m.str("drain"), ondrain)
	return err
}

func (m *readableMod) pipeOnDrain(src, dest js.Value) error {
	v, err := m.state(src)
	if err != nil {
		return err
	}
	aw := v.field(rfAwaitDrain)
	if aw.StrictEquals(dest) {
		if m.dbg.On() {
			if err := m.debug("pipeOnDrain", m.num(1)); err != nil {
				return err
			}
		}
		if err := v.setField(rfAwaitDrain, m.u.null()); err != nil {
			return err
		}
		aw = m.u.null()
	} else if v.has(rMultiAwaitDrain) {
		if m.dbg.On() {
			size, err := aw.Get("size")
			if err != nil {
				return err
			}
			if err := m.debug("pipeOnDrain", size); err != nil {
				return err
			}
		}
		if _, err := m.invoke(aw, "delete", dest); err != nil {
			return err
		}
	}
	empty := !aw.ToBoolean()
	if !empty {
		size, err := aw.Get("size")
		if err != nil {
			return err
		}
		f, _ := size.ToNumber()
		empty = size.IsNumber() && f == 0
	}
	if empty && v.has(rDataListening) {
		_, err := m.invoke(src, "resume")
		return err
	}
	return nil
}

func (m *readableMod) pipe(c js.FunctionCall) (js.Value, error) {
	r := m.r
	src, dest, pipeOpts := c.This, c.Argument(0), c.Argument(1)
	v, err := m.state(src)
	if err != nil {
		return js.Value{}, err
	}
	pipes := v.field(rfPipes)
	n, err := pipes.Length()
	if err != nil {
		return js.Value{}, err
	}
	if n == 1 && !v.has(rMultiAwaitDrain) {
		v.on(rMultiAwaitDrain)
		var init []js.Value
		if aw := v.field(rfAwaitDrain); aw.ToBoolean() {
			arr, err := r.NewArray(aw)
			if err != nil {
				return js.Value{}, err
			}
			init = append(init, arr)
		}
		set, err := r.New(m.set, init...)
		if err != nil {
			return js.Value{}, err
		}
		if err := v.setField(rfAwaitDrain, set); err != nil {
			return js.Value{}, err
		}
	}
	if err := pipes.Push(dest); err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		if err := m.debug("pipe count=%d opts=%j", m.num(float64(n+1)), pipeOpts); err != nil {
			return js.Value{}, err
		}
	}
	doEnd := true
	if pipeOpts.ToBoolean() {
		end, err := pipeOpts.Get("end")
		if err != nil {
			return js.Value{}, err
		}
		doEnd = !(end.IsBool() && !end.ToBoolean())
	}
	if doEnd {
		process, err := goutil.Global(r, "process")
		if err != nil {
			return js.Value{}, err
		}
		for _, name := range []string{"stdout", "stderr"} {
			s, err := process.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			if dest.StrictEquals(s) {
				doEnd = false
			}
		}
	}
	state, err := r.NewArray(make([]js.Value, rpSlots)...)
	if err != nil {
		return js.Value{}, err
	}
	if err := state.SetIndex(rpSrc, src); err != nil {
		return js.Value{}, err
	}
	if err := state.SetIndex(rpDest, dest); err != nil {
		return js.Value{}, err
	}
	for slot, t := range m.pipeT {
		if t == nil {
			continue
		}
		fn, err := t.New(state)
		if err != nil {
			return js.Value{}, err
		}
		if err := state.SetIndex(int64(slot), fn); err != nil {
			return js.Value{}, err
		}
	}
	endFn := at0(state, rpUnpipe)
	if doEnd {
		endFn = at0(state, rpOnend)
	}
	if v.has(rEndEmitted) {
		err = m.nextTick(endFn)
	} else {
		_, err = m.invoke(src, "once", m.str("end"), endFn)
	}
	if err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(dest, "on", m.str("unpipe"), at0(state, rpOnunpipe)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(src, "on", m.str("data"), at0(state, rpOndata)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.prependListener.Call(js.Value{}, dest, m.str("error"), at0(state, rpOnerror)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(dest, "once", m.str("close"), at0(state, rpOnclose)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.invoke(dest, "once", m.str("finish"), at0(state, rpOnfinish)); err != nil {
		return js.Value{}, err
	}
	return dest, m.r.InFrame(m.fr.pipeEmit, src, func() error {
		if err := m.emit(dest, "pipe", src); err != nil {
			return err
		}
		need, err := dest.Get("writableNeedDrain")
		if err != nil {
			return err
		}
		if need.IsBool() && need.ToBoolean() {
			m.r.MoveFrame(m.fr.pipePauseNow)
			return m.pipePause(state, src, dest)
		}
		if v.has(rFlowing) {
			return nil
		}
		if m.dbg.On() {
			if err := m.debug("pipe resume"); err != nil {
				return err
			}
		}
		m.r.MoveFrame(m.fr.pipeResume)
		_, err = m.invoke(src, "resume")
		return err
	})
}

func (m *readableMod) unpipe(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, dest := c.This, c.Argument(0)
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	info, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := info.Set("hasUnpiped", r.Bool(false)); err != nil {
		return js.Value{}, err
	}
	pipes := v.field(rfPipes)
	n, err := pipes.Length()
	if err != nil || n == 0 {
		return this, err
	}
	if !dest.ToBoolean() {
		empty, err := r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		if err := v.setField(rfPipes, empty); err != nil {
			return js.Value{}, err
		}
		return this, r.InFrame(m.fr.unpipeAllPause, this, func() error {
			if _, err := m.invoke(this, "pause"); err != nil {
				return err
			}
			r.MoveFrame(m.fr.unpipeAllEmit)
			for i := int64(0); i < n; i++ {
				info, err := r.NewObject()
				if err != nil {
					return err
				}
				if err := info.Set("hasUnpiped", r.Bool(false)); err != nil {
					return err
				}
				if err := m.emit(at0(pipes, int(i)), "unpipe", this, info); err != nil {
					return err
				}
			}
			return nil
		})
	}
	index := int64(-1)
	for i := int64(0); i < n; i++ {
		if at0(pipes, int(i)).StrictEquals(dest) {
			index = i
			break
		}
	}
	if index == -1 {
		return this, nil
	}
	if _, err := m.invoke(pipes, "splice", m.num(float64(index)), m.num(1)); err != nil {
		return js.Value{}, err
	}
	return this, r.InFrame(m.fr.unpipeEmit, this, func() error {
		if n == 1 {
			r.MoveFrame(m.fr.unpipePause)
			if _, err := m.invoke(this, "pause"); err != nil {
				return err
			}
			r.MoveFrame(m.fr.unpipeEmit)
		}
		return m.emit(dest, "unpipe", this, info)
	})
}

// isEvent reports whether ev is the string name, compared in the arena with no Go string made.
func (m *readableMod) isEvent(ev js.Value, name string) bool {
	return ev.IsString() && ev.StrictEquals(m.str(name))
}

func (m *readableMod) on(c js.FunctionCall) (js.Value, error) {
	this, ev := c.This, c.Argument(0)
	res, err := m.eeOnFn.call(m.eeOn, this, ev, c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case m.isEvent(ev, "data"):
		v.on(rDataListening)
		n, err := m.invoke(this, "listenerCount", m.str("readable"))
		if err != nil {
			return js.Value{}, err
		}
		if f, _ := n.ToNumber(); f > 0 {
			v.on(rReadableListening)
		}
		if v.mask(rHasFlowing|rFlowing) != rHasFlowing {
			if _, err := m.invoke(this, "resume"); err != nil {
				return js.Value{}, err
			}
		}
	case m.isEvent(ev, "readable"):
		if !v.has(rEndEmitted | rReadableListening) {
			v.setBits(v.bits()&^(rFlowing|rEmittedReadable) | rReadableListening | rNeedReadable | rHasFlowing)
			if m.dbg.On() {
				if err := m.debug("on readable"); err != nil {
					return js.Value{}, err
				}
			}
			if v.length() != 0 {
				err = m.emitReadable(this)
			} else if !v.has(rReading) {
				err = m.nextTick(m.nReadingNT, this)
			}
			if err != nil {
				return js.Value{}, err
			}
		}
	}
	return res, nil
}

func (m *readableMod) removeListener(c js.FunctionCall) (js.Value, error) {
	this, ev := c.This, c.Argument(0)
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	res, err := m.eeRemoveFn.call(m.eeRemoveListener, this, ev, c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	switch {
	case m.isEvent(ev, "readable"):
		err = m.nextTick(m.updateListeningNT, this)
	case m.isEvent(ev, "data"):
		n, err := m.invoke(this, "listenerCount", m.str("data"))
		if err != nil {
			return js.Value{}, err
		}
		if f, _ := n.ToNumber(); f == 0 {
			v.off(rDataListening)
		}
	}
	return res, err
}

func (m *readableMod) removeAllListeners(c js.FunctionCall) (js.Value, error) {
	res, err := m.eeRemoveAllFn.call(m.eeRemoveAll, c.This, c.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	if ev := c.Argument(0); ev.IsUndefined() || m.isEvent(ev, "readable") {
		err = m.nextTick(m.updateListeningNT, c.This)
	}
	return res, err
}

func (m *readableMod) updateReadableListening(self js.Value) error {
	v, err := m.state(self)
	if err != nil {
		return err
	}
	n, err := m.invoke(self, "listenerCount", m.str("readable"))
	if err != nil {
		return err
	}
	if f, _ := n.ToNumber(); f > 0 {
		v.on(rReadableListening)
	} else {
		v.off(rReadableListening)
	}
	switch {
	case v.mask(rHasPaused|rPaused|rResumeScheduled) == rHasPaused|rResumeScheduled:
		v.on(rHasFlowing | rFlowing)
	case v.has(rDataListening):
		err = m.r.InFrame(m.fr.updateResume, js.Value{}, func() error {
			_, err := m.invoke(self, "resume")
			return err
		})
	case !v.has(rReadableListening):
		v.off(rHasFlowing | rFlowing)
	}
	return err
}

func (m *readableMod) resume(c js.FunctionCall) (js.Value, error) {
	this := c.This
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	if !v.has(rFlowing) {
		if m.dbg.On() {
			if err := m.debug("resume"); err != nil {
				return js.Value{}, err
			}
		}
		b := v.bits() | rHasFlowing
		if b&rReadableListening == 0 {
			b |= rFlowing
		} else {
			b &^= rFlowing
		}
		v.setBits(b)
		if !v.has(rResumeScheduled) {
			v.on(rResumeScheduled)
			if err := m.nextTick(m.resumeNT, this, v.s); err != nil {
				return js.Value{}, err
			}
		}
	}
	v.setBits(v.bits()&^rPaused | rHasPaused)
	return this, nil
}

// resumeNow is node's resume_.
func (m *readableMod) resumeNow(stream js.Value, v rs) error {
	if m.dbg.On() {
		if err := m.debug("resume", m.r.Bool(v.has(rReading))); err != nil {
			return err
		}
	}
	return m.r.InFrame(m.fr.resumeRead, js.Value{}, func() error {
		if !v.has(rReading) {
			if _, err := m.readFn.invoke(stream, m.num(0)); err != nil {
				return err
			}
		}
		v.off(rResumeScheduled)
		m.r.MoveFrame(m.fr.resumeEmit)
		if err := m.emit(stream, "resume"); err != nil {
			return err
		}
		m.r.MoveFrame(m.fr.resumeFlow)
		if err := m.flow(stream); err != nil {
			return err
		}
		if v.mask(rFlowing|rReading) == rFlowing {
			m.r.MoveFrame(m.fr.resumeReadMore)
			_, err := m.readFn.invoke(stream, m.num(0))
			return err
		}
		return nil
	})
}

func (m *readableMod) pause(c js.FunctionCall) (js.Value, error) {
	this := c.This
	v, err := m.state(this)
	if err != nil {
		return js.Value{}, err
	}
	if m.dbg.On() {
		if err := m.debug("call pause"); err != nil {
			return js.Value{}, err
		}
	}
	if v.mask(rHasFlowing|rFlowing) != rHasFlowing {
		if m.dbg.On() {
			if err := m.debug("pause"); err != nil {
				return js.Value{}, err
			}
		}
		v.setBits(v.bits()&^rFlowing | rHasFlowing)
		if err := m.r.InFrame(m.fr.pause, this, func() error { return m.emit(this, "pause") }); err != nil {
			return js.Value{}, err
		}
	}
	v.on(rHasPaused | rPaused)
	return this, nil
}

func (m *readableMod) wrapTemplates() error {
	r := m.r
	for _, x := range []struct {
		event string
		fn    func(c js.FunctionCall, data, this, stream js.Value) error
	}{
		{"data", func(c js.FunctionCall, data, this, stream js.Value) error {
			ok, err := m.pushFn.invoke(this, c.Argument(0))
			if err != nil || ok.ToBoolean() {
				return err
			}
			pause, err := stream.Get("pause")
			if err != nil || !pause.ToBoolean() {
				return err
			}
			if err := data.SetIndex(wPaused, r.Bool(true)); err != nil {
				return err
			}
			_, err = m.invoke(stream, "pause")
			return err
		}},
		{"end", func(_ js.FunctionCall, _, this, _ js.Value) error {
			_, err := m.pushFn.invoke(this, m.u.null())
			return err
		}},
		{"error", func(c js.FunctionCall, _, this, _ js.Value) error {
			return m.d.errorOrDestroy(this, c.Argument(0), false)
		}},
		{"close", func(_ js.FunctionCall, _, this, _ js.Value) error {
			_, err := m.invoke(this, "destroy")
			return err
		}},
		{"destroy", func(_ js.FunctionCall, _, this, _ js.Value) error {
			_, err := m.invoke(this, "destroy")
			return err
		}},
		{"_read", func(_ js.FunctionCall, data, _, stream js.Value) error {
			if !at0(data, wPaused).ToBoolean() {
				return nil
			}
			resume, err := stream.Get("resume")
			if err != nil || !resume.ToBoolean() {
				return err
			}
			if err := data.SetIndex(wPaused, r.Bool(false)); err != nil {
				return err
			}
			_, err = m.invoke(stream, "resume")
			return err
		}},
	} {
		fn := x.fn
		t, err := r.NewFunctionTemplate("", 1, func(c js.FunctionCall) (js.Value, error) {
			return js.Value{}, fn(c, c.Data, at0(c.Data, wThis), at0(c.Data, wStream))
		})
		if err != nil {
			return err
		}
		m.wrapT = append(m.wrapT, wrapListener{x.event, t})
	}
	return nil
}

type wrapListener struct {
	event string
	t     *js.FunctionTemplate
}

func (m *readableMod) wrap(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, stream := c.This, c.Argument(0)
	data, err := r.NewArray(this, stream, r.Bool(false))
	if err != nil {
		return js.Value{}, err
	}
	for _, l := range m.wrapT {
		fn, err := l.t.New(data)
		if err != nil {
			return js.Value{}, err
		}
		if l.event == "_read" {
			err = this.Set("_read", fn)
		} else {
			_, err = m.invoke(stream, "on", m.str(l.event), fn)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	keys, err := stream.Keys()
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range keys[min(1, len(keys)):] {
		own, err := this.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		if !own.IsUndefined() {
			continue
		}
		f, err := stream.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		if !f.IsFunction() {
			continue
		}
		bound, err := m.invoke(f, "bind", stream)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.Set(k, bound); err != nil {
			return js.Value{}, err
		}
	}
	return this, nil
}
