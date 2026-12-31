//go:build arm64 || amd64

package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// tier2Builtins snapshots, for a compile of flat function root with callees, how the free globals
// they name read and which builtin functions they may call (baseline.Tier2Request.Globals,
// Builtins). Nothing for a module of another realm than the running one.
func (vm *VM) tier2Builtins(root int, callees map[int]*baseline.Tier2Callee) (map[int]bool, map[string]baseline.Tier2Builtin) {
	m := vm.modules[vm.fnMid[root]]
	if m.scopeObj != vm.globalObj || vm.globalObj == 0 {
		return nil, nil
	}
	globals, builtins := map[int]bool{}, map[string]baseline.Tier2Builtin{}
	fns := []int{root}
	for c := range callees {
		fns = append(fns, c)
	}
	slices.Sort(fns)
	for _, f := range fns {
		p := &m.art.Funcs[f-int(m.fnBase)]
		body := m.art.Code[p.Entry : p.Entry+p.Length]
		for at := 0; at+bytecode.InstrSize <= len(body); at += bytecode.InstrSize {
			op, _, b, c := bytecode.DecodeAt(body, at)
			switch op {
			case bytecode.OpGetGlobal, bytecode.OpGetGlobalLex:
				if vm.tier2Global(m, uint32(b)) {
					globals[int(b)] = true
				}
			case bytecode.OpMethodGuard:
				if r := bytecode.MethodGuardRows(); int(c) < len(r) && r[c].Holder == "Math" {
					if bi, ok := vm.tier2Builtin(r[c].Method, int(r[c].ID)); ok {
						builtins["Math."+r[c].Method] = bi
					}
				}
			case bytecode.OpGetProp:
				name := vm.tier2ConstName(m, uint32(c))
				var id int
				switch name {
				case "imul":
					id = value.MathImulID
				case "pow":
					id = value.MathPowID
				default:
					continue
				}
				if bi, ok := vm.tier2MathBuiltin(name, id); ok {
					builtins["Math."+name] = bi
				}
			}
		}
	}
	return globals, builtins
}

func (vm *VM) tier2ConstName(m *module, k uint32) string {
	if int(k) >= len(m.art.Constants) || !m.art.Constants[k].IsStringConst() {
		return ""
	}
	if i := int(m.art.Constants[k].StringConstIndex()); i < len(m.art.Strings) {
		return m.art.Strings[i]
	}
	return ""
}

// tier2Global reports whether name const k of module m reads from its global box cache: its entry is
// live, for a data property.
func (vm *VM) tier2Global(m *module, k uint32) bool {
	if m.gcacheRef == 0 || k >= m.numConsts {
		return false
	}
	c := mem.Ref(m.gcacheRef)
	seen := vm.mem.ReadU32(c, value.GCacheEntriesOff+int(k)*value.GCacheEntrySize+4)
	return seen&value.GCacheDataMask == vm.mem.ReadU32(c, value.GCacheGenOff)
}

// tier2Builtin is the Math builtin name of method guard row row, as the table records it.
func (vm *VM) tier2Builtin(name string, row int) (baseline.Tier2Builtin, bool) {
	holder := vm.methodGuardWord(row, bytecode.MGSlotHolder)
	probe := vm.methodGuardWord(row, bytecode.MGSlotProbe)
	if probe == 0 {
		return baseline.Tier2Builtin{}, false
	}
	return baseline.Tier2Builtin{Holder: holder, At: probe + mem.CellHeaderSize,
		Key: vm.methodGuardWord(row, bytecode.MGSlotKey), Fn: vm.methodGuardWord(row, bytecode.MGSlotFn)}, true
}

// tier2MathBuiltin is Math.name, a builtin with no method guard row, where Math still has it.
func (vm *VM) tier2MathBuiltin(name string, id int) (baseline.Tier2Builtin, bool) {
	holder := vm.methodGuardWord(bytecode.MGMathFloor, bytecode.MGSlotHolder)
	fn := vm.mathMethodRefs[id]
	if holder == 0 || fn == 0 {
		return baseline.Tier2Builtin{}, false
	}
	key, err := vm.internPropKey(name)
	if err != nil {
		return baseline.Tier2Builtin{}, false
	}
	cell, off, flags, found := vm.ownEntry(holder, key)
	if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 {
		return baseline.Tier2Builtin{}, false
	}
	if raw := vm.entryRaw(cell, off); !raw.IsFunction() || raw.Ref() != fn {
		return baseline.Tier2Builtin{}, false
	}
	return baseline.Tier2Builtin{Holder: holder, At: cell + mem.CellHeaderSize + uint32(off), Key: key, Fn: fn}, true
}
