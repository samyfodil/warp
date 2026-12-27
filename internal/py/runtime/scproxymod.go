package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
)

// The _scproxy module (Modules/_scproxy.c): urllib's view of the system proxy settings, over
// hostos.ProxyConfig. A host without it has no _scproxy, as CPython has none off macOS.

func (r *Runtime) proxyConfig() (hostos.ProxyConfig, bool) {
	pc, ok := r.hostOS().Proc.(hostos.ProxyConfig)
	return pc, ok
}

func scproxyNoArgs(name string, fn func(r *Runtime, pc hostos.ProxyConfig) (Value, error)) {
	modFn("_scproxy", name, func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 0 {
			return Value{}, raise("TypeError", "_scproxy.%s() takes no arguments (%d given)", name, len(args))
		}
		pc, _ := r.proxyConfig()
		return fn(r, pc)
	})
}

// systemProxies reads the settings with the GIL released, as _scproxy does.
func (r *Runtime) systemProxies(pc hostos.ProxyConfig) (*hostos.Proxies, error) {
	var p *hostos.Proxies
	err := r.allowThreads(func() error {
		p = pc.SystemProxies()
		return nil
	})
	return p, err
}

func lazyInit82() {
	spec("_scproxy").present = func(r *Runtime) bool {
		_, ok := r.proxyConfig()
		return ok
	}
	scproxyNoArgs("_get_proxy_settings", func(r *Runtime, pc hostos.ProxyConfig) (Value, error) {
		p, err := r.systemProxies(pc)
		if err != nil || p == nil {
			return None, err
		}
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		if err := r.dictSetStr(mem.Ref(d.Payload), "exclude_simple", Bool(p.ExcludeSimple)); err != nil {
			return Value{}, err
		}
		if p.Exceptions != nil {
			items := make([]Value, len(p.Exceptions))
			for i, e := range p.Exceptions {
				items[i] = None
				if e.OK {
					if items[i], err = r.newStr(e.Host); err != nil {
						return Value{}, err
					}
					r.hold(items[i])
				}
			}
			t, err := r.newTuple(items)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSetStr(mem.Ref(d.Payload), "exceptions", t); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
	scproxyNoArgs("_get_proxies", func(r *Runtime, pc hostos.ProxyConfig) (Value, error) {
		d, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(d)
		p, err := r.systemProxies(pc)
		if err != nil {
			return Value{}, err
		}
		if p == nil {
			return d, nil
		}
		for _, s := range p.Servers {
			url := "http://" + s.Host
			if s.HasPort {
				url += fmt.Sprintf(":%d", s.Port)
			}
			v, err := r.newStr(url)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSetStr(mem.Ref(d.Payload), s.Scheme, v); err != nil {
				return Value{}, err
			}
		}
		return d, nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit82) }
