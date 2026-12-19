package v8

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// v8Lib is the package's modules in a Runtime, v8, internal/heap_utils and
// internal/v8/startup_snapshot, with the frames of their files.
type v8Lib struct {
	r                 *js.Runtime
	l                 *goutil.Lib
	fv8, fheap, fsnap *goutil.Frames

	heap *heapUtils
	snap *startupSnapshot
}

type v8LibKey struct{}

func libOf(r *js.Runtime) *v8Lib {
	if lib, ok := r.Data(v8LibKey{}).(*v8Lib); ok {
		return lib
	}
	lib := &v8Lib{
		r: r, l: goutil.NewLib(r), fv8: goutil.NewFrames(r, v8Script), fheap: goutil.NewFrames(r, heapUtilsScript),
		fsnap: goutil.NewFrames(r, startupSnapshotScript),
	}
	r.SetData(v8LibKey{}, lib)
	return lib
}

type source int

const (
	fromRequire source = iota
	fromBinding
	fromPrimordials
)

// An importSpec is what a module takes at load, in node's order: require(mod), internalBinding(mod)
// or primordials, and the value at path in it; with no dst it is only loaded.
type importSpec struct {
	from source
	mod  string
	path []string
	dst  *js.Value
}

func imp(mod string, dst *js.Value, path ...string) importSpec {
	return importSpec{fromRequire, mod, path, dst}
}

func bind(name string, dst *js.Value, path ...string) importSpec {
	return importSpec{fromBinding, name, path, dst}
}

func prim(dst *js.Value, path ...string) importSpec {
	return importSpec{fromPrimordials, "", path, dst}
}

// take loads imports in order, keeping each value.
func (lib *v8Lib) take(imports ...importSpec) error {
	for _, q := range imports {
		var v js.Value
		var err error
		switch q.from {
		case fromRequire:
			v, err = builtin.Require(lib.r, q.mod)
		case fromBinding:
			v, err = builtin.Binding(lib.r, q.mod)
		default:
			v, err = builtin.Primordials(lib.r)
		}
		for _, k := range q.path {
			if err != nil {
				break
			}
			v, err = lib.l.Get(v, k)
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

// A fnSpec is a function declaration of node's: its name, length and Go body.
type fnSpec struct {
	dst    *js.Value
	name   string
	length int
	body   js.Func
}

func fn(dst *js.Value, name string, length int, body js.Func) fnSpec {
	return fnSpec{dst, name, length, body}
}

// functions makes fns, keeping each in its dst.
func (lib *v8Lib) functions(fns ...fnSpec) error {
	for _, f := range fns {
		v, err := lib.l.Function(f.name, f.length, f.body)
		if err != nil {
			return err
		}
		*f.dst = v.Keep()
	}
	return nil
}

// A methodSpec is a method of a class body: its key (a string or a symbol), its function's name,
// length and Go body, and where to keep the function, if anywhere.
type methodSpec struct {
	dst    *js.Value
	key    any
	name   string
	length int
	body   js.Func
}

func method(dst *js.Value, key any, name string, length int, body js.Func) methodSpec {
	return methodSpec{dst, key, name, length, body}
}

// methods defines ms on proto as a class body does: not enumerable, writable and configurable.
func (lib *v8Lib) methods(proto js.Value, ms ...methodSpec) error {
	for _, m := range ms {
		f, err := lib.r.NewScopedMethod(m.name, m.length, m.body)
		if err != nil {
			return err
		}
		if m.dst != nil {
			*m.dst = f.Keep()
		}
		if err := proto.DefineDataProperty(m.key, f, true, false, true); err != nil {
			return err
		}
	}
	return nil
}
