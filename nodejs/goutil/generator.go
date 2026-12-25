package goutil

import "github.com/samyfodil/warp/js"

// Generator functions whose bodies are Go. A generator object one makes is of the function's
// prototype, which inherits next, return and throw from an object standing for %GeneratorPrototype%
// (one per Runtime), which inherits from %GeneratorPrototype%: the intrinsic next, return and
// throw take only the VM's generators. The stand-in sits between the function's prototype and
// %GeneratorPrototype%, where node's chain has none. A generator's state is in its internal
// fields; the body's locals are the fields from GenFields on.

// The internal fields of every Go generator.
const (
	genBrand = iota
	genState
	genStep
	GenFields
)

// The states of a generator.
const (
	genStart = iota
	genSuspended
	genRunning
	genDone
)

// A GenMode is how a generator is resumed: by next, return or throw.
type GenMode int

const (
	GenNext GenMode = iota
	GenReturn
	GenThrow
)

var genModeNames = [...]string{"next", "return", "throw"}

// A GenStep runs a generator's body, resumed by mode with v, to its next yield (the value yielded)
// or its end (done, the value returned); start is the first next. A generator resumed at its
// start by return or throw, or after its end, does not run its body.
type GenStep func(g js.Value, mode GenMode, v js.Value, start bool) (out js.Value, done bool, err error)

// GenComplete is the completion a body without a try or a yield* has when return or throw resumes
// it: done with v, or v thrown.
func GenComplete(r *js.Runtime, mode GenMode, v js.Value) (js.Value, bool, error) {
	if mode == GenThrow {
		return js.Value{}, true, r.Throw(v)
	}
	return v, true, nil
}

type generatorsKey struct{}

// generators is a Runtime's Go generators: the stand-in for %GeneratorPrototype%, the brand in each
// generator's field, and the generator functions' bodies.
type generators struct {
	proto, brand js.Value
	steps        []GenStep
}

func generatorsOf(r *js.Runtime) (*generators, error) {
	if gs, ok := r.Data(generatorsKey{}).(*generators); ok {
		return gs, nil
	}
	genProto, err := r.Intrinsic("GeneratorPrototype")
	if err != nil {
		return nil, err
	}
	proto, err := r.NewObjectWithPrototype(genProto)
	if err != nil {
		return nil, err
	}
	brand, err := r.NewObject()
	if err != nil {
		return nil, err
	}
	gs := &generators{proto: proto.Keep(), brand: brand.Keep()}
	for mode, name := range genModeNames {
		mode, site := GenMode(mode), r.FrameSite(name, "", 0, 0)
		fn, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (out js.Value, err error) {
			return out, r.InFrame(site, c.This, func() (err error) {
				out, err = gs.resume(r, c.This, mode, c.Argument(0))
				return err
			})
		})
		if err != nil {
			return nil, err
		}
		if err := proto.DefineDataProperty(name, fn, true, false, true); err != nil {
			return nil, err
		}
	}
	r.SetData(generatorsKey{}, gs)
	return gs, nil
}

// GeneratorFunction makes the generator function name of length length, whose generators run
// step. Each call makes a generator of fields internal fields after GenFields, which init sets
// from the call.
func GeneratorFunction(r *js.Runtime, name string, length, fields int, init func(c js.FunctionCall, g js.Value) error, step GenStep) (js.Value, error) {
	gs, err := generatorsOf(r)
	if err != nil {
		return js.Value{}, err
	}
	index := len(gs.steps)
	gs.steps = append(gs.steps, step)
	var self js.Value
	fn, err := r.NewScopedMethod(name, length, func(c js.FunctionCall) (js.Value, error) {
		proto, err := self.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		if !proto.IsObject() {
			proto = gs.proto
		}
		g, err := r.NewObjectWithPrototype(proto)
		if err == nil {
			err = g.SetInternalFieldCount(GenFields + fields)
		}
		if err == nil {
			err = g.SetInternalField(genBrand, gs.brand)
		}
		if err == nil {
			err = g.SetInternalFieldNumber(genStep, float64(index))
		}
		if err == nil {
			err = g.SetInternalFieldNumber(genState, genStart)
		}
		if err == nil {
			err = init(c, g)
		}
		return g, err
	})
	if err != nil {
		return js.Value{}, err
	}
	self = fn.Keep()
	genFuncProto, err := r.Intrinsic("GeneratorFunctionPrototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := fn.SetPrototype(genFuncProto); err != nil {
		return js.Value{}, err
	}
	proto, err := r.NewObjectWithPrototype(gs.proto)
	if err != nil {
		return js.Value{}, err
	}
	if err := r.SetClassName(proto, name); err != nil {
		return js.Value{}, err
	}
	return fn, fn.DefineDataProperty("prototype", proto, true, false, false)
}

// resume is the stand-in's next, return or throw on g with v.
func (gs *generators) resume(r *js.Runtime, g js.Value, mode GenMode, v js.Value) (js.Value, error) {
	if !g.IsObject() || g.InternalFieldCount() < GenFields || !GenField(g, genBrand).StrictEquals(gs.brand) {
		return js.Value{}, r.ThrowTypeError("Method [Generator].prototype.%s called on incompatible receiver %s", genModeNames[mode], r.NoSideEffectsToString(g))
	}
	state := GenInt(g, genState)
	if state == genRunning {
		return js.Value{}, r.ThrowTypeError("Generator is already running")
	}
	if state == genDone || state == genStart && mode != GenNext {
		g.SetInternalFieldNumber(genState, genDone)
		if mode == GenNext {
			return r.NewIterResult(js.Value{}, true)
		}
		out, _, err := GenComplete(r, mode, v)
		if err != nil {
			return js.Value{}, err
		}
		return r.NewIterResult(out, true)
	}
	g.SetInternalFieldNumber(genState, genRunning)
	out, done, err := gs.steps[GenInt(g, genStep)](g, mode, v, state == genStart)
	if err != nil || done {
		g.SetInternalFieldNumber(genState, genDone)
		if err != nil {
			return js.Value{}, err
		}
		return r.NewIterResult(out, true)
	}
	g.SetInternalFieldNumber(genState, genSuspended)
	return r.NewIterResult(out, false)
}

// GenField is g's internal field i.
func GenField(g js.Value, i int) js.Value {
	v, _ := g.GetInternalField(i)
	return v
}

// GenInt is g's internal field i, a number.
func GenInt(g js.Value, i int) int {
	f, _ := g.GetInternalFieldNumber(i)
	return int(f)
}
