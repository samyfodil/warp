package console

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

type globalKey struct{}

// Global is the runtime's global console, made on first use as node's bootstrap makes it: the
// Console prototype's methods bound to a namespace object over an empty one (global.js), wrapped
// with the console V8 gave the context (internal/util/inspector.js's wrapConsole, which also takes
// V8's profile, profileEnd, timeStamp, context and createTask), its streams process.stdout and
// process.stderr on first use.
func Global(r *js.Runtime) (js.Value, error) {
	if g, ok := r.Data(globalKey{}).(js.Value); ok {
		return g, nil
	}
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	g, err := s.newGlobal()
	if err != nil {
		return js.Value{}, err
	}
	r.SetData(globalKey{}, g)
	return g, nil
}

func (s *state) newGlobal() (js.Value, error) {
	r := s.r
	g, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	empty, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := g.SetPrototype(empty); err != nil {
		return js.Value{}, err
	}
	keys, err := s.ownKeys.Call(js.Value{}, s.proto)
	if err != nil {
		return js.Value{}, err
	}
	props, err := r.Iterate(keys)
	if err != nil {
		return js.Value{}, err
	}
	defineProperty, err := r.Get("Reflect")
	if err != nil {
		return js.Value{}, err
	}
	if defineProperty, err = defineProperty.Get("defineProperty"); err != nil {
		return js.Value{}, err
	}
	for _, p := range props {
		if p.IsString() && p.String() == "constructor" {
			continue
		}
		desc, err := s.getOwnPropertyDescriptor.Call(js.Value{}, s.proto, p)
		if err != nil {
			return js.Value{}, err
		}
		v, err := desc.Get("value")
		if err != nil {
			return js.Value{}, err
		}
		if v.IsFunction() {
			name, err := v.Get("name")
			if err != nil {
				return js.Value{}, err
			}
			bound, err := s.bind.Call(v, g)
			if err != nil {
				return js.Value{}, err
			}
			if err := bound.DefineDataProperty("name", name, false, false, true); err != nil {
				return js.Value{}, err
			}
			if err := desc.Set("value", bound); err != nil {
				return js.Value{}, err
			}
		}
		if _, err := defineProperty.Call(js.Value{}, g, p, desc); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := s.invoke(g, s.sym["kBindProperties"], s.val(true), s.val("auto")); err != nil {
		return js.Value{}, err
	}
	if err := g.Set("Console", s.ctor); err != nil {
		return js.Value{}, err
	}
	vmConsole, err := r.Get("console")
	if err != nil {
		return js.Value{}, err
	}
	if vmConsole.IsObject() {
		names, err := vmConsole.Keys()
		if err != nil {
			return js.Value{}, err
		}
		for _, key := range names {
			vm, err := vmConsole.Get(key)
			if err != nil {
				return js.Value{}, err
			}
			own, err := s.hasOwn.Call(js.Value{}, g, s.val(key))
			if err != nil {
				return js.Value{}, err
			}
			if !own.ToBoolean() {
				if err := g.Set(key, vm); err != nil {
					return js.Value{}, err
				}
				continue
			}
			node, err := g.Get(key)
			if err != nil {
				return js.Value{}, err
			}
			wrapped, err := s.bind.Call(s.consoleCall, g, vm, node)
			if err != nil {
				return js.Value{}, err
			}
			if err := wrapped.DefineDataProperty("name", s.val(key), false, false, true); err != nil {
				return js.Value{}, err
			}
			if err := g.Set(key, wrapped); err != nil {
				return js.Value{}, err
			}
		}
	}
	process, err := r.Get("process")
	if err != nil {
		return js.Value{}, err
	}
	if _, err := s.invoke(g, s.sym["kBindStreamsLazy"], process); err != nil {
		return js.Value{}, err
	}
	return g, nil
}

// Enable makes the global console node's, as bootstrap/node.js exposes it: a writable,
// configurable, non-enumerable namespace replacing V8's. Node owns console output from then on,
// so the runtime's console delegate is dropped. process must be enabled first.
func Enable(r *js.Runtime) error {
	g, err := Global(r)
	if err != nil {
		return err
	}
	global, err := r.GlobalObject()
	if err != nil {
		return err
	}
	r.SetConsoleDelegate(nil)
	return global.DefineDataProperty("console", g, true, false, true)
}

func init() {
	require.RegisterCoreModule("internal/console/global", func(r *js.Runtime, module js.Value) error {
		g, err := Global(r)
		if err != nil {
			return err
		}
		return module.Set("exports", g)
	})
	require.RegisterCoreModule("internal/console/constructor", func(r *js.Runtime, module js.Value) error {
		s, err := get(r)
		if err != nil {
			return err
		}
		exports, err := r.NewObject()
		if err != nil {
			return err
		}
		init, err := r.NewFunction("initializeGlobalConsole", func(call js.FunctionCall) (js.Value, error) {
			process, err := r.Get("process")
			if err != nil {
				return js.Value{}, err
			}
			return s.invoke(call.Argument(0), s.sym["kBindStreamsLazy"], process)
		})
		if err != nil {
			return err
		}
		for _, kv := range []struct {
			k string
			v js.Value
		}{{"Console", s.ctor}, {"kBindStreamsLazy", s.sym["kBindStreamsLazy"]}, {"kBindProperties", s.sym["kBindProperties"]}, {"initializeGlobalConsole", init}} {
			if err := exports.Set(kv.k, kv.v); err != nil {
				return err
			}
		}
		return module.Set("exports", exports)
	})
}
