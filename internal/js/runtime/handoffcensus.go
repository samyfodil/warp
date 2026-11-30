package runtime

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// WithHandoffCensus has the VM count the instructions machine code hands to Go (HandoffCensus), at a
// cost to every handoff.
func WithHandoffCensus() Option {
	return func(vm *VM) { vm.census = map[string]int{} }
}

// HandoffCensus is what WithHandoffCensus counted: the handoffs by op, a call's or a construct's by
// its callee ("Construct host Map", "Call js derived Foo"), and the calls a builtin's kernel left to
// its Go builtin by the builtin's id ("Whole 7", coreout.WholeX). Nil without the option.
func (vm *VM) HandoffCensus() map[string]int { return vm.census }

// countHandoff counts the handoff of instruction ip of flat function idx, before its step runs.
func (vm *VM) countHandoff(frame mem.Ref, idx int, ip uint32) {
	fn := vm.protoRef(uint32(idx))
	op, a, b, c := bytecode.DecodeAt(vm.art.Code, int(fn.Entry)+int(ip)*bytecode.InstrSize)
	key := op.String()
	switch op {
	case bytecode.OpCall, bytecode.OpConstruct:
		key += " " + vm.censusCallee(vm.getReg(frame, b+1))
		if op == bytecode.OpCall && strings.Contains(key, "host") {
			// What a host function was called on: this and the first argument, by kind; through
			// uncurryThis the first argument is this.
			args := []value.Value{vm.getReg(frame, b)}
			for i := range min(int(c), 2) {
				args = append(args, vm.getReg(frame, b+2+uint16(i)))
			}
			if strings.Contains(key, "bound call") {
				args = args[1:]
			}
			for i, v := range args[:min(len(args), 2)] {
				key += fmt.Sprintf(" %c=%s", "ta"[i], vm.censusKind(v))
			}
		}
	case bytecode.OpGetProp:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + " ." + vm.censusName(c)
	case bytecode.OpSetProp:
		key += " " + vm.censusRecv(vm.getReg(frame, a)) + " ." + vm.censusName(b)
	case bytecode.OpGetIndex:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + " [" + vm.censusRecv(vm.getReg(frame, c)) + "]"
	case bytecode.OpSetIndex:
		key += " " + vm.censusRecv(vm.getReg(frame, a)) + " [" + vm.censusRecv(vm.getReg(frame, b)) + "]"
	case bytecode.OpBuiltinFold:
		key += fmt.Sprintf(" %d", c)
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpBitAnd,
		bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr, bytecode.OpEq,
		bytecode.OpNeq, bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte:
		key += " " + vm.censusKind(vm.getReg(frame, b)) + ", " + vm.censusKind(vm.getReg(frame, c))
	}
	vm.census[key]++
}

// censusName is property-name constant idx's content.
func (vm *VM) censusName(idx uint16) string {
	if ref, ok := vm.propKeyRef(idx); ok {
		return vm.strContentBE(ref)
	}
	return "?"
}

// censusRecv names what a receiver or a key is: a primitive's kind (a short string's content too),
// an object's by its internal cell.
func (vm *VM) censusRecv(v value.Value) string {
	switch {
	case v.IsString():
		// A long string is not read: a loop indexing one would read all of it at every step.
		if vm.strLen(v.Ref()) <= 24 {
			return "str " + strconv.Quote(vm.strContentBE(v.Ref()))
		}
		return "str"
	case !v.IsObjectLike():
		return fmt.Sprintf("kind%d", v.Kind)
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 {
		return "obj"
	}
	switch tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag {
	case value.TagFuncCell:
		return "fn"
	case value.TagElements, value.TagArrayDict:
		return "arr"
	case value.TagTypedArray:
		return "ta"
	case value.TagProxy:
		return "proxy"
	default:
		return fmt.Sprintf("tag%d", tag)
	}
}

// censusKind is censusRecv without a string's content.
func (vm *VM) censusKind(v value.Value) string {
	if v.IsString() {
		return "str"
	}
	return vm.censusRecv(v)
}

// censusCallee names a callee by what it is and its name.
func (vm *VM) censusCallee(v value.Value) string {
	if !v.IsObjectLike() {
		return "non-object"
	}
	name := vm.functionName(v.Ref())
	cell := vm.objInternal(v.Ref())
	if cell == 0 {
		return "object " + name
	}
	switch tag := vm.mem.Cell(mem.Ref(cell)).Tag; tag {
	case value.TagFuncCell:
	case value.TagProxy:
		return "proxy"
	case value.TagBound:
		// A bound function names its target; uncurryThis's (a bound call) the function it calls.
		target := value.NewObject(vm.readU32(cell, value.BoundTargetOff))
		if vm.functionName(target.Ref()) == "call" {
			return "bound call → " + vm.censusCallee(vm.readBox(vm.readU32(cell, value.BoundThisOff)))
		}
		return "bound → " + vm.censusCallee(target)
	default:
		return fmt.Sprintf("tag%d %s", tag, name)
	}
	if vm.readU32(cell, value.FuncKindOff) == value.FuncKindHost {
		return "host " + name
	}
	p := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	switch {
	case p.DerivedCtor:
		return "js derived " + name
	case p.IsClassCtor:
		return "js class " + name
	case p.IsAsync || p.IsGenerator:
		return "js suspendable " + name
	}
	return "js " + name
}
