package http

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// freeListMod is node's "internal/freelist" (lib/internal/freelist.js): the FreeList class the http
// parsers' pool is made from.
type freeListMod struct {
	r                                        *js.Runtime
	alloc, free                              goutil.HostFn
	name, ctor, max, list, length, pop, push js.PropKey
	reflectApply                             js.Value
	fr                                       [nFLSites]js.FrameSite
}

// The reads and calls of FreeList's constructor and methods, at node's positions.
const (
	flNewName = iota
	flNewCtor
	flNewMax
	flNewList
	flAllocList
	flAllocLength
	flAllocMore
	flAllocPopList
	flAllocPop
	flAllocCtor
	flAllocApply
	flFreeList
	flFreeLength
	flFreeMax
	flFreeLess
	flFreePushList
	flFreePush
	nFLSites
)

var flSites = [nFLSites]struct {
	name         string
	line, column int
}{
	flNewName: {"new FreeList", 9, 15}, flNewCtor: {"new FreeList", 10, 15}, flNewMax: {"new FreeList", 11, 14},
	flNewList:   {"new FreeList", 12, 15},
	flAllocList: {"alloc", 16, 17}, flAllocLength: {"alloc", 16, 22}, flAllocMore: {"alloc", 16, 29},
	flAllocPopList: {"alloc", 17, 12}, flAllocPop: {"alloc", 17, 17}, flAllocCtor: {"alloc", 18, 25},
	flAllocApply: {"alloc", 18, 7},
	flFreeList:   {"free", 22, 14}, flFreeLength: {"free", 22, 19}, flFreeMax: {"free", 22, 33}, flFreeLess: {"free", 22, 26},
	flFreePushList: {"free", 23, 12}, flFreePush: {"free", 23, 17},
}

type freeListKey struct{}

func init() {
	builtin.RegisterInternal("internal/freelist", loadFreeList)
}

// freeListOf is the runtime's internal/freelist, loaded.
func freeListOf(r *js.Runtime) (*freeListMod, error) {
	if m, ok := r.Data(freeListKey{}).(*freeListMod); ok {
		return m, nil
	}
	if _, err := builtin.Require(r, "internal/freelist"); err != nil {
		return nil, err
	}
	m, _ := r.Data(freeListKey{}).(*freeListMod)
	return m, nil
}

func loadFreeList(r *js.Runtime, module js.Value) error {
	m := &freeListMod{r: r}
	for i, s := range flSites {
		m.fr[i] = r.FrameSite(s.name, "node:internal/freelist", s.line, s.column)
	}
	for _, k := range []struct {
		dst  *js.PropKey
		name string
	}{
		{&m.name, "name"}, {&m.ctor, "ctor"}, {&m.max, "max"}, {&m.list, "list"}, {&m.length, "length"},
		{&m.pop, "pop"}, {&m.push, "push"},
	} {
		var err error
		if *k.dst, err = r.PropKey(k.name); err != nil {
			return err
		}
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if m.reflectApply, err = prim.Get("ReflectApply"); err != nil {
		return err
	}
	m.reflectApply = m.reflectApply.Keep()
	class, err := goutil.Class(r, "FreeList", 3, r.NewLentFunction, m.construct)
	if err != nil {
		return err
	}
	proto, err := class.Get("prototype")
	if err != nil {
		return err
	}
	for _, mt := range []struct {
		name   string
		length int
		fn     js.Func
		host   *goutil.HostFn
		key    string
	}{{"alloc", 0, m.allocJS, &m.alloc, "alloc"}, {"free", 1, m.freeJS, &m.free, "free"}} {
		f, err := r.NewLentMethod(mt.name, mt.length, mt.fn)
		if err != nil {
			return err
		}
		key, err := r.PropKey(mt.key)
		if err != nil {
			return err
		}
		*mt.host = goutil.HostFn{V: f.Keep(), Fn: mt.fn, K: key}
		if err := proto.DefineDataProperty(mt.name, f, true, false, true); err != nil {
			return err
		}
	}
	r.SetData(freeListKey{}, m)
	return module.Set("exports", class)
}

// construct is the constructor(name, max, ctor): the list's fields, in node's order.
func (m *freeListMod) construct(c js.FunctionCall) (js.Value, error) {
	list, err := m.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, m.r.InFrame(m.fr[flNewName], c.This, func() error {
		for i, f := range []struct {
			k js.PropKey
			v js.Value
		}{{m.name, c.Argument(0)}, {m.ctor, c.Argument(2)}, {m.max, c.Argument(1)}, {m.list, list}} {
			m.r.MoveFrame(m.fr[flNewName+i])
			if err := setProp(m.r, c.This, f.k, f.v); err != nil {
				return err
			}
		}
		return nil
	})
}

// allocJS is alloc(): a pooled object, or ctor applied to this and the arguments.
func (m *freeListMod) allocJS(c js.FunctionCall) (ret js.Value, err error) {
	r, this := m.r, c.This
	err = r.InFrame(m.fr[flAllocList], this, func() error {
		list, err := getStrict(r, this, m.list)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flAllocLength])
		n, err := getStrict(r, list, m.length)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flAllocMore])
		if more, err := lessThan(r, r.Number(0), n); err != nil {
			return err
		} else if more {
			r.MoveFrame(m.fr[flAllocPopList])
			if list, err = this.GetProp(m.list); err != nil {
				return err
			}
			r.MoveFrame(m.fr[flAllocPop])
			ret, err = m.call(list, m.pop, "this.list.pop")
			return err
		}
		r.MoveFrame(m.fr[flAllocCtor])
		ctor, err := this.GetProp(m.ctor)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flAllocApply])
		if ctor.IsFunction() {
			ret, err = ctor.Call(this, c.Arguments...)
			return err
		}
		args, err := r.NewArray(c.Arguments...)
		if err != nil {
			return err
		}
		ret, err = m.reflectApply.Call(js.Value{}, ctor, this, args)
		return err
	})
	return ret, err
}

// freeJS is free(obj): obj is kept when the pool is not full.
func (m *freeListMod) freeJS(c js.FunctionCall) (ret js.Value, err error) {
	r, this := m.r, c.This
	ret = r.Bool(false)
	err = r.InFrame(m.fr[flFreeList], this, func() error {
		list, err := getStrict(r, this, m.list)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flFreeLength])
		n, err := getStrict(r, list, m.length)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flFreeMax])
		limit, err := this.GetProp(m.max)
		if err != nil {
			return err
		}
		r.MoveFrame(m.fr[flFreeLess])
		if less, err := lessThan(r, n, limit); err != nil || !less {
			return err
		}
		r.MoveFrame(m.fr[flFreePushList])
		if list, err = this.GetProp(m.list); err != nil {
			return err
		}
		r.MoveFrame(m.fr[flFreePush])
		if _, err := m.call(list, m.push, "this.list.push", c.Argument(0)); err != nil {
			return err
		}
		ret = r.Bool(true)
		return nil
	})
	return ret, err
}

// call is o.k(...args), name the call's text in the TypeError for an o.k that is not a function.
func (m *freeListMod) call(o js.Value, k js.PropKey, name string, args ...js.Value) (js.Value, error) {
	f, err := getStrict(m.r, o, k)
	if err != nil {
		return js.Value{}, err
	}
	return callMethod(m.r, f, o, name, args...)
}
