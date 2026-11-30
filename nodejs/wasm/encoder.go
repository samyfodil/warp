package wasm

import (
	"errors"

	"github.com/samyfodil/wazy/binary"
)

// The small modules the JS API generates: a glue module importing each item a JS import namespace
// names from where it lives and exporting it under the name the importer asks for, and a module
// defining one memory, global or table a JS constructor made. wazy links by module, and has no way to
// make a memory, global or table outside a module.

const (
	externFunc   = 0
	externTable  = 1
	externMemory = 2
	externGlobal = 3
	externTag    = 4
)

var errUnsupportedType = errors.New("a typed reference cannot cross between modules here")

type wasmBuf []byte

func (b *wasmBuf) byte(x byte) { *b = append(*b, x) }

func (b *wasmBuf) u32(x uint64) {
	for {
		c := byte(x & 0x7f)
		x >>= 7
		if x != 0 {
			c |= 0x80
		}
		*b = append(*b, c)
		if x == 0 {
			return
		}
	}
}

func (b *wasmBuf) s64(x int64) {
	for {
		c := byte(x & 0x7f)
		x >>= 7
		done := (x == 0 && c&0x40 == 0) || (x == -1 && c&0x40 != 0)
		if !done {
			c |= 0x80
		}
		*b = append(*b, c)
		if done {
			return
		}
	}
}

func (b *wasmBuf) name(s string) {
	b.u32(uint64(len(s)))
	*b = append(*b, s...)
}

// valType encodes a value type: a number or vector type, or an abstract reference.
func (b *wasmBuf) valType(t binary.ValueType) error {
	if t>>8 != 0 {
		return errUnsupportedType
	}
	b.byte(byte(t))
	return nil
}

func (b *wasmBuf) limits(min uint64, max *uint64, shared bool) {
	flags := byte(0)
	if max != nil {
		flags |= 1
	}
	if shared {
		flags |= 2
	}
	b.byte(flags)
	b.u32(min)
	if max != nil {
		b.u32(*max)
	}
}

func (b *wasmBuf) section(id byte, body wasmBuf) {
	b.byte(id)
	b.u32(uint64(len(body)))
	*b = append(*b, body...)
}

func header() wasmBuf { return wasmBuf{0, 'a', 's', 'm', 1, 0, 0, 0} }

// glueItem is one item of a glue module: imported as name from module, typed as imp says, exported
// as as.
type glueItem struct {
	module, name, as string
	imp              binary.Import
	funcType         *binary.FunctionType
}

// glueModule is a module importing each item and exporting it again.
func glueModule(items []glueItem) ([]byte, error) {
	var types, imports, exports wasmBuf
	nTypes := 0
	counts := map[byte]int{}
	var exp []struct {
		kind byte
		idx  int
		as   string
	}
	imports.u32(uint64(len(items)))
	for _, it := range items {
		imports.name(it.module)
		imports.name(it.name)
		kind := byte(it.imp.Type)
		imports.byte(kind)
		switch kind {
		case externFunc:
			if err := funcType(&types, it.funcType); err != nil {
				return nil, err
			}
			imports.u32(uint64(nTypes))
			nTypes++
		case externTable:
			t := it.imp.DescTable
			if err := imports.valType(t.Type); err != nil {
				return nil, err
			}
			imports.limits(t.Min, t.Max, false)
		case externMemory:
			m := it.imp.DescMem
			var max *uint64
			if m.IsMaxEncoded {
				max = &m.Max
			}
			imports.limits(m.Min, max, m.IsShared)
		case externGlobal:
			if err := imports.valType(it.imp.DescGlobal.ValType); err != nil {
				return nil, err
			}
			imports.byte(boolByte(it.imp.DescGlobal.Mutable))
		case externTag:
			imports.byte(0)
			if err := funcType(&types, it.funcType); err != nil {
				return nil, err
			}
			imports.u32(uint64(nTypes))
			nTypes++
		default:
			return nil, errUnsupportedType
		}
		exp = append(exp, struct {
			kind byte
			idx  int
			as   string
		}{kind, counts[kind], it.as})
		counts[kind]++
	}
	exports.u32(uint64(len(exp)))
	for _, e := range exp {
		exports.name(e.as)
		exports.byte(e.kind)
		exports.u32(uint64(e.idx))
	}
	out := header()
	var typeSec wasmBuf
	typeSec.u32(uint64(nTypes))
	typeSec = append(typeSec, types...)
	out.section(1, typeSec)
	out.section(2, imports)
	out.section(7, exports)
	return out, nil
}

func funcType(b *wasmBuf, ft *binary.FunctionType) error {
	b.byte(0x60)
	b.u32(uint64(len(ft.Params)))
	for _, p := range ft.Params {
		if err := b.valType(p); err != nil {
			return err
		}
	}
	b.u32(uint64(len(ft.Results)))
	for _, r := range ft.Results {
		if err := b.valType(r); err != nil {
			return err
		}
	}
	return nil
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// memoryModule defines and exports one memory, "m".
func memoryModule(min uint64, max *uint64, shared bool) []byte {
	var mem, exports wasmBuf
	mem.u32(1)
	mem.limits(min, max, shared)
	exports.u32(1)
	exports.name("m")
	exports.byte(externMemory)
	exports.u32(0)
	out := header()
	out.section(5, mem)
	out.section(7, exports)
	return out
}

// globalModule defines and exports one global, "g", initialized to the raw value v (a number's
// bits; a reference global starts null and is set after).
func globalModule(t binary.ValueType, mutable bool, v uint64) ([]byte, error) {
	var globals, exports wasmBuf
	globals.u32(1)
	if err := globals.valType(t); err != nil {
		return nil, err
	}
	globals.byte(boolByte(mutable))
	switch t {
	case 0x7f: // i32
		globals.byte(0x41)
		globals.s64(int64(int32(uint32(v))))
	case 0x7e: // i64
		globals.byte(0x42)
		globals.s64(int64(v))
	case 0x7d: // f32
		globals.byte(0x43)
		bits := uint32(v)
		globals = append(globals, byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
	case 0x7c: // f64
		globals.byte(0x44)
		for i := 0; i < 8; i++ {
			globals.byte(byte(v >> (8 * i)))
		}
	case 0x70, 0x6f: // funcref, externref: ref.null
		globals.byte(0xd0)
		globals.byte(byte(t))
	default:
		return nil, errUnsupportedType
	}
	globals.byte(0x0b)
	exports.u32(1)
	exports.name("g")
	exports.byte(externGlobal)
	exports.u32(0)
	out := header()
	out.section(6, globals)
	out.section(7, exports)
	return out, nil
}

// fnDef is a defined function of a generated module: its type index and body (without the end).
type fnDef struct {
	typ  int
	body wasmBuf
}

// moduleSpec is a generated module: types, imports (as glue items, kind and type taken from them),
// defined functions, globals (an init expression each, without the end), declared function
// references, and exports (name, kind, index).
type moduleSpec struct {
	types    []*binary.FunctionType
	imports  []glueItem
	funcs    []fnDef
	tables   []binary.Table
	globals  []specGlobal
	declared []int
	exports  []specExport
}

type specGlobal struct {
	typ  binary.GlobalType
	init wasmBuf
}

type specExport struct {
	name string
	kind byte
	idx  int
}

// typeIndex returns the index of ft in the spec's types, adding it.
func (m *moduleSpec) typeIndex(ft *binary.FunctionType) int {
	for i, t := range m.types {
		if sameType(t, ft) {
			return i
		}
	}
	m.types = append(m.types, ft)
	return len(m.types) - 1
}

func sameType(a, b *binary.FunctionType) bool {
	if len(a.Params) != len(b.Params) || len(a.Results) != len(b.Results) {
		return false
	}
	for i := range a.Params {
		if a.Params[i] != b.Params[i] {
			return false
		}
	}
	for i := range a.Results {
		if a.Results[i] != b.Results[i] {
			return false
		}
	}
	return true
}

func (m *moduleSpec) encode() ([]byte, error) {
	out := header()
	var types wasmBuf
	types.u32(uint64(len(m.types)))
	for _, t := range m.types {
		if err := funcType(&types, t); err != nil {
			return nil, err
		}
	}
	out.section(1, types)
	if len(m.imports) > 0 {
		var imports wasmBuf
		imports.u32(uint64(len(m.imports)))
		for _, it := range m.imports {
			imports.name(it.module)
			imports.name(it.name)
			imports.byte(byte(it.imp.Type))
			switch byte(it.imp.Type) {
			case externFunc:
				imports.u32(uint64(m.typeIndexOf(it.funcType)))
			case externTable:
				t := it.imp.DescTable
				if err := imports.valType(t.Type); err != nil {
					return nil, err
				}
				imports.limits(t.Min, t.Max, false)
			case externGlobal:
				if err := imports.valType(it.imp.DescGlobal.ValType); err != nil {
					return nil, err
				}
				imports.byte(boolByte(it.imp.DescGlobal.Mutable))
			default:
				return nil, errUnsupportedType
			}
		}
		out.section(2, imports)
	}
	if len(m.funcs) > 0 {
		var fs wasmBuf
		fs.u32(uint64(len(m.funcs)))
		for _, f := range m.funcs {
			fs.u32(uint64(f.typ))
		}
		out.section(3, fs)
	}
	if len(m.tables) > 0 {
		var ts wasmBuf
		ts.u32(uint64(len(m.tables)))
		for _, t := range m.tables {
			if err := ts.valType(t.Type); err != nil {
				return nil, err
			}
			ts.limits(t.Min, t.Max, false)
		}
		out.section(4, ts)
	}
	if len(m.globals) > 0 {
		var gs wasmBuf
		gs.u32(uint64(len(m.globals)))
		for _, g := range m.globals {
			if err := gs.valType(g.typ.ValType); err != nil {
				return nil, err
			}
			gs.byte(boolByte(g.typ.Mutable))
			gs = append(gs, g.init...)
			gs.byte(0x0b)
		}
		out.section(6, gs)
	}
	var exports wasmBuf
	exports.u32(uint64(len(m.exports)))
	for _, e := range m.exports {
		exports.name(e.name)
		exports.byte(e.kind)
		exports.u32(uint64(e.idx))
	}
	out.section(7, exports)
	if len(m.declared) > 0 {
		var elems wasmBuf
		elems.u32(1)
		elems.byte(3) // declarative, function indices
		elems.byte(0) // elemkind funcref
		elems.u32(uint64(len(m.declared)))
		for _, f := range m.declared {
			elems.u32(uint64(f))
		}
		out.section(9, elems)
	}
	if len(m.funcs) > 0 {
		var code wasmBuf
		code.u32(uint64(len(m.funcs)))
		for _, f := range m.funcs {
			var body wasmBuf
			body.u32(0) // no locals
			body = append(body, f.body...)
			body.byte(0x0b)
			code.u32(uint64(len(body)))
			code = append(code, body...)
		}
		out.section(10, code)
	}
	return out, nil
}

func (m *moduleSpec) typeIndexOf(ft *binary.FunctionType) int {
	for i, t := range m.types {
		if sameType(t, ft) {
			return i
		}
	}
	return 0
}
