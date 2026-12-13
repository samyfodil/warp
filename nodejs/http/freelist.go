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
	frPop, frCtor, frPush                    js.FrameSite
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
	m.frPop = r.FrameSite("alloc", "node:internal/freelist", 17, 17)
	m.frCtor = r.FrameSite("alloc", "node:internal/freelist", 18, 7)
	m.frPush = r.FrameSite("free", "node:internal/freelist", 23, 17)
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

func (m *freeListMod) construct(c js.FunctionCall) (js.Value, error) {
	list, err := m.r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		k js.PropKey
		v js.Value
	}{{m.name, c.Argument(0)}, {m.ctor, c.Argument(2)}, {m.max, c.Argument(1)}, {m.list, list}} {
		if err := setProp(m.r, c.This, f.k, f.v); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// allocJS is alloc(): a pooled object, or ctor applied to this and the arguments.
func (m *freeListMod) allocJS(c js.FunctionCall) (ret js.Value, err error) {
	list, err := getStrict(m.r, c.This, m.list)
	if err != nil {
		return js.Value{}, err
	}
	n, err := getStrict(m.r, list, m.length)
	if err != nil {
		return js.Value{}, err
	}
	if more, err := lessThan(m.r, m.r.Number(0), n); err != nil {
		return js.Value{}, err
	} else if more {
		err = m.r.InFrame(m.frPop, c.This, func() (err error) {
			ret, err = invoke(m.r, list, m.pop)
			return err
		})
		return ret, err
	}
	ctor, err := getStrict(m.r, c.This, m.ctor)
	if err != nil {
		return js.Value{}, err
	}
	err = m.r.InFrame(m.frCtor, c.This, func() (err error) {
		if ctor.IsFunction() {
			ret, err = ctor.Call(c.This, c.Arguments...)
			return err
		}
		args, err := m.r.NewArray(c.Arguments...)
		if err != nil {
			return err
		}
		ret, err = m.reflectApply.Call(js.Value{}, ctor, c.This, args)
		return err
	})
	return ret, err
}

// freeJS is free(obj): obj is kept when the pool is not full.
func (m *freeListMod) freeJS(c js.FunctionCall) (ret js.Value, err error) {
	list, err := getStrict(m.r, c.This, m.list)
	if err != nil {
		return js.Value{}, err
	}
	n, err := getStrict(m.r, list, m.length)
	if err != nil {
		return js.Value{}, err
	}
	max, err := getStrict(m.r, c.This, m.max)
	if err != nil {
		return js.Value{}, err
	}
	if less, err := lessThan(m.r, n, max); err != nil {
		return js.Value{}, err
	} else if less {
		err = m.r.InFrame(m.frPush, c.This, func() error {
			_, err := invoke(m.r, list, m.push, c.Argument(0))
			return err
		})
		return m.r.Bool(true), err
	}
	return m.r.Bool(false), nil
}
