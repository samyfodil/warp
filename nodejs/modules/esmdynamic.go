package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const dynamicScript = "node:internal/modules/esm/create_dynamic_module"

func init() { register("internal/modules/esm/create_dynamic_module", (*mod).dynamicExports) }

// esmDynamic is node's create_dynamic_module: the facade module the wasm translator makes of a
// module's imports and exports, whose evaluate callback fills the exports in through reflect.
type esmDynamic struct {
	m     *mod
	f     *frames
	debug *builtin.Debug

	createFn, importFn, exportFn     js.Value
	arrayMap, arrayJoin, stringify   js.Value // primordials
	onReadyT, initT, doneT, readyNow *js.FunctionTemplate
}

// The internal fields of the data a facade's functions share.
const (
	dynReflect = iota
	dynEvaluate
	dynReady // readyfns, a null-prototype array of the callbacks in order, a removed one the data
	dynFields
)

func (m *mod) dynamicExports() (js.Value, error) {
	r := m.r
	d := &esmDynamic{m: m, f: newFrames(r, dynamicScript), debug: builtin.Debuglog(r, "esm")}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{{&d.arrayMap, "ArrayPrototypeMap"}, {&d.arrayJoin, "ArrayPrototypeJoin"}, {&d.stringify, "JSONStringify"}} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return js.Value{}, err
		}
	}
	if d.importFn, err = goutil.Function(r, "createImport", 2, d.createImport); err != nil {
		return js.Value{}, err
	}
	if d.exportFn, err = goutil.Function(r, "createExport", 2, d.createExport); err != nil {
		return js.Value{}, err
	}
	for _, t := range []struct {
		dst    **js.FunctionTemplate
		name   string
		length int
		fn     js.Func
	}{
		{&d.onReadyT, "onReady", 1, d.onReady},
		{&d.initT, "initializeImportMeta", 2, d.initializeImportMeta},
		{&d.doneT, "", 0, d.done},
		{&d.readyNow, "", 1, d.onReadyNow},
	} {
		if *t.dst, err = r.NewFunctionTemplate(t.name, t.length, t.fn); err != nil {
			return js.Value{}, err
		}
	}
	d.createFn, err = r.NewMethod("createDynamicModule", 2, d.create)
	return d.createFn, err
}

// create is createDynamicModule(imports, exports, url = ”, evaluate): the facade module, compiled
// from the source its imports and exports make, and the reflect its evaluate is called with.
func (d *esmDynamic) create(c js.FunctionCall) (out js.Value, err error) {
	const fn = "createDynamicModule"
	r := d.m.r
	imports, exports, url, evaluate := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	if url.IsUndefined() {
		url = d.m.str("")
	}
	err = d.f.method(fn, 52, 3, js.Value{}, d.createFn, func() error {
		if d.debug.On() {
			if err := d.debug.Log(d.m.str("creating ESM facade for %s with exports: %j"), url, exports); err != nil {
				return err
			}
		}
		importLines, err := d.lines(imports, d.importFn, 54)
		if err != nil {
			return err
		}
		exportLines, err := d.lines(exports, d.exportFn, 55)
		if err != nil {
			return err
		}
		utils, err := builtin.Require(r, "internal/modules/esm/utils")
		if err != nil {
			return err
		}
		registerModule, err := utils.Get("registerModule")
		if err != nil {
			return err
		}
		compile, err := utils.Get("compileSourceTextModule")
		if err != nil {
			return err
		}
		d.f.at(fn, 59, 40)
		name, err := url.ToString()
		if err != nil {
			return err
		}
		d.f.at(fn, 59, 13)
		m, err := r.Call(compile, js.Value{}, d.m.str(name),
			d.m.str("\n"+importLines+"\n"+exportLines+"\nimport.meta.done();\n"))
		if err != nil {
			return err
		}
		data, err := d.data(evaluate)
		if err != nil {
			return err
		}
		onReady, err := d.onReadyT.New(data)
		if err != nil {
			return err
		}
		empty, err := r.NewObjectWithPrototype(d.m.null)
		if err != nil {
			return err
		}
		reflect, err := d.m.object(js.Value{}, "exports", empty, "onReady", onReady)
		if err != nil {
			return err
		}
		if err := data.SetInternalField(dynReflect, reflect); err != nil {
			return err
		}
		d.f.at(fn, 68, 15)
		n, err := goutil.Get(r, imports, d.m.str("length"))
		if err != nil {
			return err
		}
		if n.ToBoolean() {
			if empty, err = r.NewObjectWithPrototype(d.m.null); err != nil {
				return err
			}
			if err := goutil.Set(r, reflect, d.m.str("imports"), empty); err != nil {
				return err
			}
		}
		initialize, err := d.initT.New(data)
		if err != nil {
			return err
		}
		registry, err := d.m.object(d.m.null, "initializeImportMeta", initialize)
		if err != nil {
			return err
		}
		d.f.at(fn, 71, 3)
		if _, err := r.Call(registerModule, js.Value{}, m, registry); err != nil {
			return err
		}
		out, err = d.m.object(js.Value{}, "module", m, "reflect", reflect)
		return err
	})
	return out, err
}

// data is what a facade's functions share: reflect (set once made), evaluate and readyfns.
func (d *esmDynamic) data(evaluate js.Value) (js.Value, error) {
	r := d.m.r
	data, err := r.NewObjectWithPrototype(d.m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := data.SetInternalFieldCount(dynFields); err != nil {
		return js.Value{}, err
	}
	ready, err := r.NewArray()
	if err != nil {
		return js.Value{}, err
	}
	if err := ready.SetPrototype(d.m.null); err != nil {
		return js.Value{}, err
	}
	if err := data.SetInternalField(dynEvaluate, evaluate); err != nil {
		return js.Value{}, err
	}
	return data, data.SetInternalField(dynReady, ready)
}

// lines is ArrayPrototypeJoin(ArrayPrototypeMap(list, each), '\n'), on line of the source template.
func (d *esmDynamic) lines(list, each js.Value, line int) (string, error) {
	r := d.m.r
	d.f.at("createDynamicModule", line, 22)
	mapped, err := r.Call(d.arrayMap, js.Value{}, list, each)
	if err != nil {
		return "", err
	}
	d.f.at("createDynamicModule", line, 3)
	joined, err := r.Call(d.arrayJoin, js.Value{}, mapped, d.m.str("\n"))
	if err != nil {
		return "", err
	}
	return joined.ToString()
}

// createImport is the source of import impt, the index'th: its namespace, put in import.meta.imports.
func (d *esmDynamic) createImport(c js.FunctionCall) (out js.Value, err error) {
	err = d.f.method("createImport", 20, 20, c.This, d.importFn, func() error {
		path, index, err := d.literal(c)
		if err == nil {
			out = d.m.str("import * as $import_" + index + " from " + path + ";\nimport.meta.imports[" + path +
				"] = $import_" + index + ";")
		}
		return err
	})
	return out, err
}

// createExport is the source of export expt, the index'th: a binding exported under its name, whose
// get and set are put in import.meta.exports.
func (d *esmDynamic) createExport(c js.FunctionCall) (out js.Value, err error) {
	err = d.f.method("createExport", 31, 25, c.This, d.exportFn, func() error {
		name, index, err := d.literal(c)
		if err == nil {
			v := "$export_" + index
			out = d.m.str("let " + v + ";\nexport { " + v + " as " + name + " };\nimport.meta.exports[" + name +
				"] = {\n  get: () => " + v + ",\n  set: (v) => " + v + " = v,\n};")
		}
		return err
	})
	return out, err
}

// literal is JSONStringify of the map callback's element, and its index, as the template has them.
func (d *esmDynamic) literal(c js.FunctionCall) (lit, index string, err error) {
	v, err := d.m.r.Call(d.stringify, js.Value{}, c.Argument(0))
	if err != nil {
		return "", "", err
	}
	if lit, err = v.ToString(); err != nil {
		return "", "", err
	}
	index, err = c.Argument(1).ToString()
	return lit, index, err
}

// onReady is reflect.onReady before the module is evaluated: readyfns.add(cb).
func (d *esmDynamic) onReady(c js.FunctionCall) (js.Value, error) {
	ready, err := c.Data.GetInternalField(dynReady)
	if err != nil {
		return js.Value{}, err
	}
	n, err := ready.Length()
	if err != nil {
		return js.Value{}, err
	}
	cb := c.Argument(0)
	for i := int64(0); i < n; i++ {
		e, err := ready.GetIndex(i)
		if err != nil {
			return js.Value{}, err
		}
		if e.StrictEquals(cb) || e.SameAs(cb) {
			return js.Value{}, nil
		}
	}
	return js.Value{}, ready.SetIndex(n, cb)
}

// initializeImportMeta is the registry's callback that fills in the facade's import.meta: reflect's
// exports and imports, and done, which its source calls last.
func (d *esmDynamic) initializeImportMeta(c js.FunctionCall) (js.Value, error) {
	const fn = "initializeImportMeta"
	r := d.m.r
	meta, data := c.Argument(0), c.Data
	return js.Value{}, d.f.in(fn, 74, 30, func() error {
		reflect, err := data.GetInternalField(dynReflect)
		if err != nil {
			return err
		}
		exports, err := goutil.Get(r, reflect, d.m.str("exports"))
		if err != nil {
			return err
		}
		d.f.at(fn, 74, 22)
		if err := goutil.Set(r, meta, d.m.str("exports"), exports); err != nil {
			return err
		}
		key := d.m.str("imports")
		d.f.at(fn, 75, 19)
		imports, err := goutil.Get(r, reflect, key)
		if err != nil {
			return err
		}
		if imports.ToBoolean() {
			d.f.at(fn, 76, 32)
			if imports, err = goutil.Get(r, reflect, key); err != nil {
				return err
			}
			d.f.at(fn, 76, 24)
			if err := goutil.Set(r, meta, key, imports); err != nil {
				return err
			}
		}
		done, err := d.doneT.New(data)
		if err != nil {
			return err
		}
		d.f.at(fn, 78, 19)
		return goutil.Set(r, meta, d.m.str("done"), done)
	})
}

// done is import.meta.done: evaluate(reflect), then reflect.onReady calls its callback at once, and
// the callbacks readyfns holds run, each removed as it runs.
func (d *esmDynamic) done(c js.FunctionCall) (js.Value, error) {
	const fn = "meta.done"
	r := d.m.r
	data := c.Data
	return js.Value{}, d.f.in(fn, 79, 9, func() error {
		reflect, err := data.GetInternalField(dynReflect)
		if err != nil {
			return err
		}
		evaluate, err := data.GetInternalField(dynEvaluate)
		if err != nil {
			return err
		}
		if !evaluate.IsFunction() {
			return r.ThrowTypeError("evaluate is not a function")
		}
		if _, err := r.Call(evaluate, js.Value{}, reflect); err != nil {
			return err
		}
		now, err := d.readyNow.New(data)
		if err != nil {
			return err
		}
		d.f.at(fn, 80, 25)
		if err := goutil.Set(r, reflect, d.m.str("onReady"), now); err != nil {
			return err
		}
		ready, err := data.GetInternalField(dynReady)
		if err != nil {
			return err
		}
		// A Set's iteration: what is added while it runs, after an entry it passed too, is visited.
		for i := int64(0); ; i++ {
			n, err := ready.Length()
			if err != nil {
				return err
			}
			if i >= n {
				return nil
			}
			cb, err := ready.GetIndex(i)
			if err != nil {
				return err
			}
			if cb.SameAs(data) {
				continue
			}
			if err := ready.SetIndex(i, data); err != nil {
				return err
			}
			d.f.at(fn, 83, 11)
			if !cb.IsFunction() {
				return r.ThrowTypeError("fn is not a function")
			}
			if _, err := r.Call(cb, js.Value{}, reflect); err != nil {
				return err
			}
		}
	})
}

// onReadyNow is reflect.onReady once the module is evaluated: cb(reflect).
func (d *esmDynamic) onReadyNow(c js.FunctionCall) (out js.Value, err error) {
	r := d.m.r
	err = d.f.in("reflect.onReady", 80, 35, func() error {
		reflect, err := c.Data.GetInternalField(dynReflect)
		if err != nil {
			return err
		}
		cb := c.Argument(0)
		if !cb.IsFunction() {
			return r.ThrowTypeError("cb is not a function")
		}
		out, err = r.Call(cb, js.Value{}, reflect)
		return err
	})
	return out, err
}
