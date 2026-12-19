package builtin

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

type importFrom int

const (
	fromRequire importFrom = iota
	fromBinding
	fromPrimordials
)

// An Import is a value a module of node's lib takes as it loads: an export of require(mod), of
// internalBinding(mod) or of primordials, read along a path of property names. One with no
// destination only loads its module.
type Import struct {
	from importFrom
	mod  string
	path []string
	dst  *js.Value
}

// Imp is require(mod), read along path into dst.
func Imp(mod string, dst *js.Value, path ...string) Import {
	return Import{fromRequire, mod, path, dst}
}

// Bind is internalBinding(name), read along path into dst.
func Bind(name string, dst *js.Value, path ...string) Import {
	return Import{fromBinding, name, path, dst}
}

// Prim is primordials, read along path into dst.
func Prim(dst *js.Value, path ...string) Import {
	return Import{fromPrimordials, "", path, dst}
}

// Take loads imports in the order given, node's order of a module's requires, keeping each value
// in its destination.
func Take(r *js.Runtime, l *goutil.Lib, imports ...Import) error {
	for _, q := range imports {
		var v js.Value
		var err error
		switch q.from {
		case fromRequire:
			v, err = Require(r, q.mod)
		case fromBinding:
			v, err = Binding(r, q.mod)
		default:
			v, err = Primordials(r)
		}
		for _, k := range q.path {
			if err != nil {
				break
			}
			v, err = l.Get(v, k)
		}
		if err != nil {
			return err
		}
		if q.dst != nil {
			*q.dst = v.Keep()
		}
	}
	return nil
}
