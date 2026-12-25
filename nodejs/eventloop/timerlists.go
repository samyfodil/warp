package eventloop

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// node's lib/internal/timers.js in Go (docs/87 step 2): the timer lists and their priority queue,
// insert and the linked lists' operations, the refed counts, and the callbacks the loop's phases
// call, processTimers and processImmediate.
//
// A Timeout's and an Immediate's state is node's own properties: util.inspect shows every one, and
// scripts and node's other modules read and write them, so Go reads and writes them where node keeps
// them, by PropKey (a symbol's through the engine's key cache). What only node's code read is Go's:
// the lists by duration and their queue, the immediate queues' ends, the warnings given. Each list
// is still a TimersList heading its timers' linked list (_idleNext, _idlePrev), as a timer's
// inspection shows it.

const timeoutMax = 1<<31 - 1

// A timerList is a TimersList: the timers of one duration, in the order they were inserted. Its
// object is held until the list leaves timerListMap (dropList), not until Go collects the timerList.
type timerList struct {
	g                 js.Global // its TimersList object
	expiry, id, msecs float64
	pos               int // its index in the queue
}

// obj is l's TimersList object, the zero Value once l was dropped.
func (l *timerList) obj() js.Value {
	v, _ := l.g.Value()
	return v
}

// dropList is `delete timerListMap[msecs]` for l.
func (t *Timers) dropList(l *timerList) {
	delete(t.lists, listKey(l.msecs))
	l.g.Reset()
}

// The fields of the object holding the immediate queues' ends: immediateQueue's, and
// outstandingQueue's (the immediates an exception left); and processImmediate's prevImmediate, kept
// there because each immediate runs in a handle scope of its own.
const (
	qHead = iota
	qTail
	qOutHead
	qOutTail
	qPrev
	qCount
)

// listKey is the key of timerListMap[msecs]: -0 is 0, and every NaN one key, as their property
// names are.
func listKey(msecs float64) float64 {
	switch {
	case msecs == 0:
		return 0
	case math.IsNaN(msecs):
		return -0.5
	}
	return msecs
}

// infoAdd adds delta to a field of immediateInfo or timeoutInfo, wrapping as the C++ uint32_t does.
func (t *Timers) infoAdd(info *js.View, field int, delta uint32) (old, now uint32) {
	old = info.Uint32(field)
	now = old + delta
	info.SetUint32(field, now)
	return old, now
}

// incRefCount and decRefCount count the refed timers in timeoutInfo[0]; the timer handle is refed
// while it is not 0.
func (t *Timers) incRefCount() {
	if old, _ := t.infoAdd(&t.loop.timeoutInfo, 0, 1); old == 0 {
		t.loop.timer.refed = true
	}
}

func (t *Timers) decRefCount() {
	if _, now := t.infoAdd(&t.loop.timeoutInfo, 0, ^uint32(0)); now == 0 {
		t.loop.timer.refed = false
	}
}

func (t *Timers) refedTimers() int32 {
	return int32(t.loop.timeoutInfo.Uint32(0))
}

// compare is compareTimersLists.
func compareLists(a, b *timerList) float64 {
	if d := a.expiry - b.expiry; d != 0 {
		return d
	}
	return a.id - b.id
}

func (t *Timers) setPosition(l *timerList, pos int) error {
	l.pos = pos
	t.queue[pos] = l
	return l.obj().SetProp(t.k.position, t.r.Number(float64(pos)))
}

func (t *Timers) queueInsert(l *timerList) error {
	t.queue = append(t.queue, l)
	return t.percolateUp(len(t.queue) - 1)
}

func (t *Timers) percolateUp(pos int) error {
	item := t.queue[pos]
	for pos > 1 {
		parent := t.queue[pos>>1]
		if compareLists(parent, item) <= 0 {
			break
		}
		if err := t.setPosition(parent, pos); err != nil {
			return err
		}
		pos >>= 1
	}
	return t.setPosition(item, pos)
}

func (t *Timers) percolateDown(pos int) error {
	size := len(t.queue) - 1
	item := t.queue[pos]
	for pos <= size>>1 {
		child := pos << 1
		if child+1 <= size && compareLists(t.queue[child+1], t.queue[child]) < 0 {
			child++
		}
		if compareLists(item, t.queue[child]) <= 0 {
			break
		}
		if err := t.setPosition(t.queue[child], pos); err != nil {
			return err
		}
		pos = child
	}
	return t.setPosition(item, pos)
}

// removeAt is PriorityQueue's removeAt.
func (t *Timers) removeAt(pos int) error {
	size := len(t.queue) - 1
	if pos < 1 || pos > size {
		return nil
	}
	t.queue[pos] = t.queue[size]
	t.queue[size] = nil
	t.queue = t.queue[:size]
	size--
	if size > 0 && pos <= size {
		if pos > 1 && compareLists(t.queue[pos>>1], t.queue[pos]) > 0 {
			return t.percolateUp(pos)
		}
		return t.percolateDown(pos)
	}
	return nil
}

// listFor is timerListMap[msecs], made, queued and scheduled when there is none, as insert makes it.
func (t *Timers) listFor(msecs, start float64) (*timerList, error) {
	key := listKey(msecs)
	if l := t.lists[key]; l != nil {
		return l, nil
	}
	if err := t.debug("no %d list was found in insert, creating a new one", msecs); err != nil {
		return nil, err
	}
	l := &timerList{expiry: start + msecs, msecs: msecs}
	obj, err := t.newList(l)
	if err != nil {
		return nil, err
	}
	if l.g, err = t.r.NewGlobal(obj); err != nil {
		return nil, err
	}
	t.lists[key] = l
	if err := t.queueInsert(l); err != nil {
		return nil, err
	}
	if t.nextExpiry > l.expiry {
		t.loop.scheduleTimer(scheduleMs(msecs))
		t.nextExpiry = l.expiry
	}
	return l, nil
}

// scheduleMs is the binding's scheduleTimer argument as its IntegerValue.
func scheduleMs(ms float64) float64 {
	if math.IsNaN(ms) {
		return 0
	}
	return max(min(math.Trunc(ms), math.MaxInt64), math.MinInt64)
}

// newList makes l's TimersList, its links to itself.
func (t *Timers) newList(l *timerList) (js.Value, error) {
	r := t.r
	l.id = t.listID
	t.listID++
	obj, err := t.listTmpl.NewInstanceWith(t.listProto, t.null, t.null, r.Number(l.expiry), r.Number(l.id), r.Number(l.msecs), t.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := obj.SetProp(t.k.idleNext, obj); err != nil {
		return js.Value{}, err
	}
	return obj, obj.SetProp(t.k.idlePrev, obj)
}

// insert is node's insert(item, msecs, start): item at the end of the list of its duration.
func (t *Timers) insert(item js.Value, msecs, start float64) error {
	msecs = math.Trunc(msecs)
	if err := item.SetProp(t.k.idleStart, t.r.Number(start)); err != nil {
		return err
	}
	l, err := t.listFor(msecs, start)
	if err != nil {
		return err
	}
	return t.append(l.obj(), item)
}

// insertValue is insert(item, msecs) for msecs a value, coerced as MathTrunc coerces it, at the loop
// time.
func (t *Timers) insertValue(item, msecs js.Value) error {
	n, err := msecs.ToNumber()
	if err != nil {
		return err
	}
	return t.insert(item, n, t.loop.getNow())
}

// append is the linked list's append: item, taken from any list it is in, becomes list's newest.
func (t *Timers) append(list, item js.Value) error {
	k := &t.k
	next, err := item.GetProp(k.idleNext)
	if err != nil {
		return err
	}
	prev, err := item.GetProp(k.idlePrev)
	if err != nil {
		return err
	}
	if next.ToBoolean() || prev.ToBoolean() {
		if err := t.remove(item); err != nil {
			return err
		}
	}
	newest, err := list.GetProp(k.idleNext)
	if err != nil {
		return err
	}
	if err := item.SetProp(k.idleNext, newest); err != nil {
		return err
	}
	if err := item.SetProp(k.idlePrev, list); err != nil {
		return err
	}
	if err := t.set(newest, k.idlePrev, item); err != nil {
		return err
	}
	return list.SetProp(k.idleNext, item)
}

// remove is the linked list's remove.
func (t *Timers) remove(item js.Value) error {
	k := &t.k
	next, err := item.GetProp(k.idleNext)
	if err != nil {
		return err
	}
	if next.ToBoolean() {
		prev, err := item.GetProp(k.idlePrev)
		if err != nil {
			return err
		}
		if err := t.set(next, k.idlePrev, prev); err != nil {
			return err
		}
	}
	prev, err := item.GetProp(k.idlePrev)
	if err != nil {
		return err
	}
	if prev.ToBoolean() {
		if next, err = item.GetProp(k.idleNext); err != nil {
			return err
		}
		if err := t.set(prev, k.idleNext, next); err != nil {
			return err
		}
	}
	if err := item.SetProp(k.idleNext, t.null); err != nil {
		return err
	}
	return item.SetProp(k.idlePrev, t.null)
}

// set is strict-mode o.key = v.
func (t *Timers) set(o js.Value, k js.PropKey, v js.Value) error {
	if !o.IsObject() {
		return t.setKey(o, k.Value(), v)
	}
	return o.SetProp(k, v)
}

func (t *Timers) setKey(o, key, v js.Value) error {
	if !o.IsObject() {
		return goutil.Set(t.r, o, key, v)
	}
	return o.SetKeyValue(key, v)
}

// isEmpty is the linked list's isEmpty.
func (t *Timers) isEmpty(list js.Value) (bool, error) {
	next, err := list.GetProp(t.k.idleNext)
	return next.SameAs(list), err
}

// peek is the linked list's peek: its oldest item, null when it has none.
func (t *Timers) peek(list js.Value) (js.Value, error) {
	prev, err := list.GetProp(t.k.idlePrev)
	if err != nil || prev.SameAs(list) {
		return t.null, err
	}
	return prev, nil
}

// unenroll is timers.unenroll(item): the timer destroyed, out of its list, the list dropped when it
// is a refed timer's and left empty.
func (t *Timers) unenroll(item js.Value) error {
	r, k := t.r, &t.k
	destroyed, err := t.get(item, k.destroyed.Value())
	if err != nil || destroyed.ToBoolean() {
		return err
	}
	if err := t.set(item, k.destroyed, r.Bool(true)); err != nil {
		return err
	}
	if err := t.forgetPrimitive(item); err != nil {
		return err
	}
	if t.destroyHooks() {
		id, err := item.GetKey(t.asyncIDKey)
		if err != nil {
			return err
		}
		if !id.IsUndefined() {
			if err := t.emitDestroy(id); err != nil {
				return err
			}
		}
	}
	if err := t.remove(item); err != nil {
		return err
	}
	refed, err := item.GetKey(t.kRefed)
	if err != nil {
		return err
	}
	if refed.ToBoolean() {
		timeout, err := item.GetProp(k.idleTimeout)
		if err != nil {
			return err
		}
		ms, err := timeout.ToNumber()
		if err != nil {
			return err
		}
		if l := t.lists[listKey(math.Trunc(ms))]; l != nil {
			empty, err := t.isEmpty(l.obj())
			if err != nil {
				return err
			}
			if empty {
				if err := t.debug("unenroll: list empty"); err != nil {
					return err
				}
				if err := t.removeAt(l.pos); err != nil {
					return err
				}
				t.dropList(l)
			}
		}
		t.decRefCount()
	}
	return item.SetProp(k.idleTimeout, r.Number(-1))
}

// forgetPrimitive deletes the timer from knownTimersById when its id went there.
func (t *Timers) forgetPrimitive(item js.Value) error {
	has, err := item.GetKey(t.kHasPrimitive)
	if err != nil || !has.ToBoolean() {
		return err
	}
	id, err := item.GetKey(t.asyncIDKey)
	if err != nil {
		return err
	}
	return t.known.DeleteKey(id)
}

// destroyTimer is what listOnTimeout does to a timer that will not run again: destroyed, forgotten,
// uncounted, and the destroy hook told.
func (t *Timers) destroyTimer(timer, asyncID js.Value) error {
	if err := timer.SetProp(t.k.destroyed, t.r.Bool(true)); err != nil {
		return err
	}
	if err := t.forgetPrimitive(timer); err != nil {
		return err
	}
	refed, err := timer.GetKey(t.kRefed)
	if err != nil {
		return err
	}
	if refed.ToBoolean() {
		t.infoAdd(&t.loop.timeoutInfo, 0, ^uint32(0))
	}
	if t.destroyHooks() {
		return t.emitDestroy(asyncID)
	}
	return nil
}

// processTimers runs the lists due at now, the timer handle's callback, in a handle scope as
// Environment::RunTimers calls it: it returns the next expiry, negative when no refed timer is left,
// or 0 when no list is.
func (t *Timers) processTimers(now float64) (next float64, err error) {
	s := &t.sites
	err = t.r.HandleScope(func() error {
		return t.r.InFrame(s.processTimers, t.loop.process, func() error {
			if err := t.debug("process timer lists %d", now); err != nil {
				return err
			}
			t.nextExpiry = math.Inf(1)
			ran := false
			for len(t.queue) > 1 {
				l := t.queue[1]
				if l.expiry > now {
					t.nextExpiry = l.expiry
					next = t.nextExpiry
					if t.refedTimers() <= 0 {
						next = -next
					}
					return nil
				}
				if ran {
					t.r.MoveFrame(s.timersTicks)
					if err := t.loop.runNextTicks(js.Value{}); err != nil {
						return err
					}
				}
				ran = true
				t.r.MoveFrame(s.processTimers)
				if err := t.listOnTimeout(l, now); err != nil {
					return err
				}
			}
			return nil
		})
	})
	return next, err
}

// How a turn of listOnTimeout's loop ends.
const (
	timerRan  = iota // a timer was due and ran: on to the next
	listEmpty        // no timer is left
	listWait         // the oldest timer is not due: the list waits for it
)

// listOnTimeout runs the timers of l that are due at now, each in a handle scope of its own, as each
// turn of node's JS loop leaves nothing behind.
func (t *Timers) listOnTimeout(l *timerList, now float64) error {
	r, s := t.r, &t.sites
	if err := t.debug("timeout callback %d", l.msecs); err != nil {
		return err
	}
	return r.InFrame(s.listCall, js.Value{}, func() error {
		for ran := false; ; ran = true {
			step := timerRan
			if err := r.HandleScope(func() (err error) {
				step, err = t.runTimer(l, now, ran)
				return err
			}); err != nil {
				return err
			}
			switch step {
			case listWait:
				return nil
			case listEmpty:
				if err := t.debug("%d list empty", l.msecs); err != nil {
					return err
				}
				if t.lists[listKey(l.msecs)] == l {
					t.dropList(l)
					return t.removeAt(1)
				}
				return nil
			}
		}
	})
}

// runTimer is a turn of listOnTimeout's loop: l's oldest timer run if it is due at now. A list a
// timer dropped is empty, as only an empty list is dropped and nothing joins it after.
func (t *Timers) runTimer(l *timerList, now float64, ran bool) (int, error) {
	r, k, s := t.r, &t.k, &t.sites
	list := l.obj()
	if !list.IsObject() {
		return listEmpty, nil
	}
	timer, err := t.peek(list)
	if err != nil || timer.IsNull() {
		return listEmpty, err
	}
	startV, err := timer.GetProp(k.idleStart)
	if err != nil {
		return 0, err
	}
	start, err := startV.ToNumber()
	if err != nil {
		return 0, err
	}
	if diff := now - start; diff < l.msecs {
		l.expiry = math.Max(start+l.msecs, now+1)
		l.id = t.listID
		t.listID++
		if err := list.SetProp(k.expiry, r.Number(l.expiry)); err != nil {
			return 0, err
		}
		if err := list.SetProp(k.id, r.Number(l.id)); err != nil {
			return 0, err
		}
		if err := t.percolateDown(1); err != nil {
			return 0, err
		}
		return listWait, t.debug("%d list wait because diff is %d", l.msecs, diff)
	}
	if ran {
		r.MoveFrame(s.listTicks)
		if err := t.loop.runNextTicks(js.Value{}); err != nil {
			return 0, err
		}
	}
	if err := t.remove(timer); err != nil {
		return 0, err
	}
	asyncID, err := timer.GetKey(t.asyncIDKey)
	if err != nil {
		return 0, err
	}
	cb, err := timer.GetProp(k.onTimeout)
	if err != nil {
		return 0, err
	}
	if !cb.ToBoolean() {
		destroyed, err := timer.GetProp(k.destroyed)
		if err != nil || destroyed.ToBoolean() {
			return timerRan, err
		}
		return timerRan, t.destroyTimer(timer, asyncID)
	}
	prior, err := t.exchangeFrame(timer)
	if err != nil {
		return 0, err
	}
	r.MoveFrame(s.listBefore)
	reread, err := t.emitBefore(timer, asyncID)
	if err != nil {
		return 0, err
	}
	repeat, err := timer.GetProp(k.repeat)
	if err != nil {
		return 0, err
	}
	restart := math.NaN()
	if repeat.ToBoolean() {
		restart = t.loop.getNow()
	}
	cbErr := t.callTimeout(timer, cb, reread)
	if err := t.timeoutRan(timer, asyncID, restart); err != nil {
		t.h.keepTop()
		return 0, err
	}
	if cbErr != nil {
		t.h.keepTop()
		return 0, cbErr
	}
	r.MoveFrame(s.listAfter)
	if err := t.emitAfter(asyncID); err != nil {
		return 0, err
	}
	t.setFrame(prior)
	return timerRan, nil
}

// callTimeout calls the timer's _onTimeout, cb as read unless a hook ran since, with its
// _timerArgs.
func (t *Timers) callTimeout(timer, cb js.Value, reread bool) error {
	r, k, s := t.r, &t.k, &t.sites
	args, err := timer.GetProp(k.timerArgs)
	if err != nil {
		return err
	}
	if reread {
		if cb, err = timer.GetProp(k.onTimeout); err != nil {
			return err
		}
	}
	if args.IsUndefined() {
		r.MoveFrame(s.listCall)
		_, err = r.Call(cb, timer)
		return err
	}
	r.MoveFrame(s.listCallArgs)
	return t.apply(cb, timer, args)
}

// timeoutRan is the finally of a timer's call: an interval goes back in its list, any other timer
// left in no list is destroyed.
func (t *Timers) timeoutRan(timer, asyncID js.Value, restart float64) error {
	r, k := t.r, &t.k
	repeat, err := timer.GetProp(k.repeat)
	if err != nil {
		return err
	}
	if repeat.ToBoolean() {
		timeout, err := timer.GetProp(k.idleTimeout)
		if err != nil {
			return err
		}
		if !timeout.StrictEquals(r.Number(-1)) {
			if err := timer.SetProp(k.idleTimeout, repeat); err != nil {
				return err
			}
			ms, err := repeat.ToNumber()
			if err != nil {
				return err
			}
			if math.IsNaN(restart) {
				restart = t.loop.getNow()
			}
			return t.insert(timer, ms, restart)
		}
	}
	for _, key := range []js.PropKey{k.idleNext, k.idlePrev, k.destroyed} {
		v, err := timer.GetProp(key)
		if err != nil || v.ToBoolean() {
			return err
		}
	}
	return t.destroyTimer(timer, asyncID)
}

// apply is ReflectApply(f, this, args): an array's elements as the arguments, any other args through
// Reflect.apply.
func (t *Timers) apply(f, this, args js.Value) error {
	r := t.r
	if args.IsArray() {
		n, err := args.Length()
		if err != nil {
			return err
		}
		if n <= 8 {
			var buf [8]js.Value
			list := buf[:n]
			for i := range list {
				if list[i], err = args.GetIndex(int64(i)); err != nil {
					return err
				}
			}
			_, err = r.Call(f, this, list...)
			return err
		}
	}
	_, err := r.Call(t.reflectApply, js.Value{}, f, this, args)
	return err
}

// processImmediate runs the immediates queued before it began, the check phase's callback, in a
// handle scope as Environment::CheckImmediate calls it. Each immediate runs in a scope of its own, as
// each turn of node's JS loop leaves nothing behind: the one to run is outstandingQueue.head (set
// before the first, which node sets only after it, where nothing can read it) and prevImmediate the
// queues' qPrev.
func (t *Timers) processImmediate() error {
	r, s := t.r, &t.sites
	return r.HandleScope(func() error {
		return r.InFrame(s.immCall, t.loop.process, func() error {
			q := t.queues.Fields()
			outstanding := !q.Get(qOutHead).IsNull()
			if !outstanding {
				if err := q.Set(qOutHead, q.Get(qHead)); err != nil {
					return err
				}
				if err := q.Set(qHead, t.null); err != nil {
					return err
				}
				if err := q.Set(qTail, t.null); err != nil {
					return err
				}
				t.loop.immediateInfo.SetUint32(kHasOutstanding, 1)
			}
			if err := q.Set(qPrev, js.Value{}); err != nil {
				return err
			}
			for ran := false; ; ran = true {
				more := false
				if err := r.HandleScope(func() (err error) {
					more, err = t.runImmediate(ran)
					return err
				}); err != nil || !more {
					if err != nil {
						return err
					}
					break
				}
			}
			if err := q.Set(qPrev, js.Value{}); err != nil {
				return err
			}
			if outstanding {
				if err := q.Set(qOutHead, t.null); err != nil {
					return err
				}
			}
			t.loop.immediateInfo.SetUint32(kHasOutstanding, 0)
			return nil
		})
	})
}

// runImmediate is one turn of processImmediate's loop: false once no immediate is left.
func (t *Timers) runImmediate(ran bool) (bool, error) {
	r, k, s := t.r, &t.k, &t.sites
	q := t.queues.Fields()
	immediate := q.Get(qOutHead)
	if immediate.IsNull() {
		return false, nil
	}
	if ran {
		r.MoveFrame(s.immTicks)
		if err := t.loop.runNextTicks(js.Value{}); err != nil {
			return false, err
		}
	}
	destroyed, err := immediate.GetProp(k.destroyed)
	if err != nil {
		return false, err
	}
	if destroyed.ToBoolean() {
		next, err := q.Get(qPrev).GetProp(k.idleNext)
		if err != nil {
			return false, err
		}
		return true, q.Set(qOutHead, next)
	}
	if err := immediate.SetProp(k.destroyed, r.Bool(true)); err != nil {
		return false, err
	}
	t.infoAdd(&t.loop.immediateInfo, kCount, ^uint32(0))
	refed, err := immediate.GetKey(t.kRefed)
	if err != nil {
		return false, err
	}
	if refed.ToBoolean() {
		t.infoAdd(&t.loop.immediateInfo, kRefCount, ^uint32(0))
	}
	if err := immediate.SetKeyValue(t.kRefed, t.null); err != nil {
		return false, err
	}
	if err := q.Set(qPrev, immediate); err != nil {
		return false, err
	}
	prior, err := t.exchangeFrame(immediate)
	if err != nil {
		return false, err
	}
	asyncID, err := immediate.GetKey(t.asyncIDKey)
	if err != nil {
		return false, err
	}
	r.MoveFrame(s.immBefore)
	if _, err := t.emitBefore(immediate, asyncID); err != nil {
		return false, err
	}
	cbErr := t.callImmediate(immediate)
	if err := immediate.SetProp(k.onImmediate, t.null); err != nil {
		return false, err
	}
	if t.destroyHooks() {
		if err := t.emitDestroy(asyncID); err != nil {
			return false, err
		}
	}
	next, err := immediate.GetProp(k.idleNext)
	if err != nil {
		return false, err
	}
	if err := q.Set(qOutHead, next); err != nil {
		return false, err
	}
	if cbErr != nil {
		t.h.keepTop()
		return false, cbErr
	}
	r.MoveFrame(s.immAfter)
	if err := t.emitAfter(asyncID); err != nil {
		return false, err
	}
	t.setFrame(prior)
	return true, nil
}

// callImmediate calls the immediate's _onImmediate with its _argv spread.
func (t *Timers) callImmediate(immediate js.Value) error {
	r, k, s := t.r, &t.k, &t.sites
	argv, err := immediate.GetProp(k.argv)
	if err != nil {
		return err
	}
	if !argv.ToBoolean() {
		r.MoveFrame(s.immCall)
		cb, err := immediate.GetProp(k.onImmediate)
		if err != nil {
			return err
		}
		_, err = r.Call(cb, immediate)
		return err
	}
	r.MoveFrame(s.immCallArgs)
	cb, err := immediate.GetProp(k.onImmediate)
	if err != nil {
		return err
	}
	if argv.IsArray() {
		return t.apply(cb, immediate, argv)
	}
	list, err := r.Iterate(argv)
	if err != nil {
		return err
	}
	_, err = r.Call(cb, immediate, list...)
	return err
}

// appendImmediate is immediateQueue.append(item).
func (t *Timers) appendImmediate(item js.Value) error {
	q := t.queues.Fields()
	tail := q.Get(qTail)
	if !tail.IsNull() {
		if err := tail.SetProp(t.k.idleNext, item); err != nil {
			return err
		}
		if err := item.SetProp(t.k.idlePrev, tail); err != nil {
			return err
		}
	} else if err := q.Set(qHead, item); err != nil {
		return err
	}
	return q.Set(qTail, item)
}

// removeImmediate is immediateQueue.remove(item).
func (t *Timers) removeImmediate(item js.Value) error {
	k := &t.k
	q := t.queues.Fields()
	next, err := item.GetProp(k.idleNext)
	if err != nil {
		return err
	}
	if next.ToBoolean() {
		prev, err := item.GetProp(k.idlePrev)
		if err != nil {
			return err
		}
		if err := t.set(next, k.idlePrev, prev); err != nil {
			return err
		}
	}
	prev, err := item.GetProp(k.idlePrev)
	if err != nil {
		return err
	}
	if prev.ToBoolean() {
		if next, err = item.GetProp(k.idleNext); err != nil {
			return err
		}
		if err := t.set(prev, k.idleNext, next); err != nil {
			return err
		}
	}
	if item.SameAs(q.Get(qHead)) {
		next, err := item.GetProp(k.idleNext)
		if err != nil {
			return err
		}
		if err := q.Set(qHead, next); err != nil {
			return err
		}
	}
	if item.SameAs(q.Get(qTail)) {
		prev, err := item.GetProp(k.idlePrev)
		if err != nil {
			return err
		}
		if err := q.Set(qTail, prev); err != nil {
			return err
		}
	}
	if err := item.SetProp(k.idleNext, t.null); err != nil {
		return err
	}
	return item.SetProp(k.idlePrev, t.null)
}
