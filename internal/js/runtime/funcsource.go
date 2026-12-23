package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// FunctionSource is where a JS function is defined: the script whose source defines it, its
// name, and its start position in that source, as V8 starts a function (bytecode.FuncProto.StartPos).
type FunctionSource struct {
	Script string
	Name   string
	// Position is the start position's offset in the script's source, in UTF-16 code units.
	Position int
}

// FunctionSource is where fn is defined; a bound function's is its target's. Its name is its name
// property's, if that is a string data property, as V8's JSFunction::GetDebugName has it, else
// the name it was compiled with. ok is false for a value that is not a function defined by a
// script, such as a host function.
func (vm *VM) FunctionSource(fn value.Value) (FunctionSource, bool) {
	fn, m, proto, ok := vm.scriptFunction(fn)
	if !ok {
		return FunctionSource{}, false
	}
	src, off := m.art.Source, int(proto.StartPos)-1
	if off < 0 || off > len(src) {
		return FunctionSource{}, false
	}
	name := proto.Name
	if v, ok := vm.dataProperty(fn.Ref(), "name"); ok && v.IsString() {
		name = vm.strContentBE(v.Ref())
	}
	return FunctionSource{Script: m.resourceName(), Name: name, Position: utf16Len(src[:off])}, true
}

// startLineCol is the 1-based line and column of where V8 starts function p of the module
// (bytecode.FuncProto.StartPos), as V8's Script::GetPositionInfo places it.
func (m *module) startLineCol(p *bytecode.FuncProto) (line, col int) {
	return m.lineCol(max(int(p.StartPos)-1, 0))
}

// FunctionSourceMappingURL is the `//# sourceMappingURL=` comment of the script that defines fn, a
// bound function's target (V8's Function::GetScriptOrigin().SourceMapUrl()): "" for none, or for a
// value that is not a function defined by a script.
func (vm *VM) FunctionSourceMappingURL(fn value.Value) string {
	if _, m, _, ok := vm.scriptFunction(fn); ok {
		return m.art.SourceMappingURL
	}
	return ""
}

// scriptFunction is fn, or the target of fn bound, with the unit and the proto that define it; ok
// is false for a value that is not a function defined by a script.
func (vm *VM) scriptFunction(fn value.Value) (value.Value, *module, *bytecode.FuncProto, bool) {
	for range 64 {
		if !fn.IsFunction() {
			return fn, nil, nil, false
		}
		cell := vm.objInternal(fn.Ref())
		if cell == 0 {
			return fn, nil, nil, false
		}
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagBound:
			fn = value.NewFunction(vm.readU32(cell, value.BoundTargetOff))
			continue
		case value.TagFuncCell:
			if vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
				return fn, nil, nil, false
			}
			ref := vm.readU32(cell, value.FuncTargetOff)
			m := vm.modules[vm.fnRefMid(ref)]
			return fn, m, &m.art.Funcs[vm.fnRefIdx(ref)], true
		}
		return fn, nil, nil, false
	}
	return fn, nil, nil, false
}
