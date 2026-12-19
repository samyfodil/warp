package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// FunctionSource is where a JS function is defined: the script whose source defines it, its
// name, and its start position in that source, as V8 starts a function: at its parameter list's
// opening parenthesis, or for an arrow function of one bare parameter, at that parameter.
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
	src, text := m.art.Source, proto.SourceText
	off, ok := ast.TextOffset(src, text)
	if !ok {
		if off = strings.Index(src, text); text == "" || off < 0 {
			return FunctionSource{}, false
		}
	}
	off += paramsStart(text)
	name := proto.Name
	if v, ok := vm.dataProperty(fn.Ref(), "name"); ok && v.IsString() {
		name = vm.strContentBE(v.Ref())
	}
	return FunctionSource{Script: m.resourceName(), Name: name, Position: utf16Len(src[:off])}, true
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

// paramsStart is the byte offset in text, a function's source text, of where V8 starts the
// function: its parameter list's opening parenthesis, past any computed key, or the parameter
// of an arrow function without one. A class starts at its start.
func paramsStart(text string) int {
	if isWordAt(text, 0, "class") {
		return 0
	}
	depth, last := 0, -1
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '/' && i+1 < len(text) && text[i+1] == '/':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return 0
			}
			i += end + 3
		case c == '\'' || c == '"' || c == '`':
			for i++; i < len(text) && text[i] != c; i++ {
				if text[i] == '\\' {
					i++
				}
			}
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == '(' && depth == 0:
			return i
		case c == '=' && i+1 < len(text) && text[i+1] == '>' && depth == 0:
			return max(last, 0)
		case isIdentStart(c):
			if depth == 0 {
				last = i
			}
			for i+1 < len(text) && isIdentPart(text[i+1]) {
				i++
			}
		}
	}
	return 0
}

func isWordAt(s string, i int, w string) bool {
	return strings.HasPrefix(s[i:], w) && (len(s) == i+len(w) || !isIdentPart(s[i+len(w)]))
}

func isIdentStart(c byte) bool {
	return c == '$' || c == '_' || c == '\\' || c == '#' || c >= 0x80 || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isIdentPart(c byte) bool { return c != '#' && isIdentStart(c) || '0' <= c && c <= '9' }
