// Package modules is node's lib/internal/modules (v23.11.1) in Go: the package.json reader, the
// helpers the loaders share, and the CommonJS loader.
//
// What node keeps in module variables is Go's; what a program can see or patch (Module, its
// prototype, its caches and extensions, a require function) stays a JS value, read and called
// through its properties as node's code does.
package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	npath "github.com/samyfodil/warp/nodejs/path"
)

type modKey struct{}

// mod is the modules' state for one runtime.
type mod struct {
	r    *js.Runtime
	path *npath.Go

	null, undefined, emptyObject js.Value
	jsonParse                    js.Value

	modulesBinding, fsBinding js.Value
	url                       js.Value // internal/url's exports
	urlCanParse               js.Value

	pjson *pjsonMod
	cjs   *cjsMod
	esm   *esmMod
	utils *esmUtils
	async *asyncFns
}

func modOf(r *js.Runtime) (*mod, error) {
	if m, ok := r.Data(modKey{}).(*mod); ok {
		return m, nil
	}
	m := &mod{r: r}
	if err := r.Unscoped(m.setup); err != nil {
		return nil, err
	}
	r.SetData(modKey{}, m)
	return m, nil
}

func (m *mod) setup() error {
	r := m.r
	var err error
	if m.path, err = npath.Of(r); err != nil {
		return err
	}
	if m.null, err = r.ToValue(nil); err != nil {
		return err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if m.jsonParse, err = prim.Get("JSONParse"); err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	if m.emptyObject, err = util.Get("kEmptyObject"); err != nil {
		return err
	}
	if m.modulesBinding, err = builtin.Binding(r, "modules"); err != nil {
		return err
	}
	if m.fsBinding, err = builtin.Binding(r, "fs"); err != nil {
		return err
	}
	if m.url, err = builtin.Require(r, "internal/url"); err != nil {
		return err
	}
	urlBinding, err := builtin.Binding(r, "url")
	if err != nil {
		return err
	}
	m.urlCanParse, err = urlBinding.Get("canParse")
	return err
}

// register makes load the exports of the internal module id.
func register(id string, load func(m *mod) (js.Value, error)) {
	builtin.RegisterInternal(id, func(r *js.Runtime, module js.Value) error {
		m, err := modOf(r)
		if err != nil {
			return err
		}
		var exports js.Value
		if err := r.Unscoped(func() (err error) {
			exports, err = load(m)
			return err
		}); err != nil {
			return err
		}
		return module.Set("exports", exports)
	})
}

// frames are the frames of the functions of one of node's lib files.
type frames struct {
	r      *js.Runtime
	script string
	sites  map[uint32]js.FrameSite
}

func newFrames(r *js.Runtime, script string) *frames {
	return &frames{r: r, script: script, sites: map[uint32]js.FrameSite{}}
}

// site is the frame of the function name at line:col.
func (f *frames) site(name string, line, col int) js.FrameSite {
	k := uint32(line)<<12 | uint32(col)
	s, ok := f.sites[k]
	if !ok {
		s = f.r.FrameSite(name, f.script, line, col)
		f.sites[k] = s
	}
	return s
}

// in runs fn in the frame of the function name, which a plain call made, at line:col.
func (f *frames) in(name string, line, col int, fn func() error) error {
	return f.r.InFrame(f.site(name, line, col), js.Value{}, fn)
}

// method runs fn in the frame of callee, the function name called on this, at line:col.
func (f *frames) method(name string, line, col int, this, callee js.Value, fn func() error) error {
	return f.r.InFrameOf(f.site(name, line, col), this, callee, fn)
}

// at moves the running frame, name's, to line:col.
func (f *frames) at(name string, line, col int) { f.r.MoveFrame(f.site(name, line, col)) }

// constructSite is the frame of the class name's constructor, which new called, at line:col.
func (f *frames) constructSite(name string, line, col int) js.FrameSite {
	k := 1<<31 | uint32(line)<<12 | uint32(col)
	s, ok := f.sites[k]
	if !ok {
		s = f.r.ConstructFrameSite(name, f.script, line, col)
		f.sites[k] = s
	}
	return s
}

// construct runs fn in the frame of the class name's constructor making this, at line:col.
func (f *frames) construct(name string, line, col int, this js.Value, fn func() error) error {
	return f.r.InFrame(f.constructSite(name, line, col), this, fn)
}

// constructAt moves the running constructor's frame, name's, to line:col.
func (f *frames) constructAt(name string, line, col int) {
	f.r.MoveFrame(f.constructSite(name, line, col))
}
