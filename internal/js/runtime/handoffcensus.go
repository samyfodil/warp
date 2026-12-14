package runtime

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// WithHandoffCensus has the VM count the instructions machine code hands to Go (HandoffCensus), at a
// cost to every handoff.
func WithHandoffCensus() Option {
	return func(vm *VM) { vm.census = map[string]int{} }
}

// HandoffCensus is what WithHandoffCensus counted: the handoffs by op, a call's or a construct's by
// its callee ("Construct host Map", "Call js derived Foo"), the calls a builtin's kernel left to its
// Go builtin by the builtin's id ("Whole 7", coreout.WholeX), and the host calls machine code made in
// place, with no handoff, as the handoff of their call would be named, after "GOCALL ". Nil without
// the option.
func (vm *VM) HandoffCensus() map[string]int { return vm.census }

// countHandoff counts the handoff of instruction ip of flat function idx, before its step runs.
func (vm *VM) countHandoff(frame mem.Ref, idx int, ip uint32) {
	key := vm.censusKey(frame, idx, ip)
	if vm.censusWhy != "" {
		key += " why:" + vm.censusWhy
		vm.censusWhy = ""
	}
	vm.census[key]++
}

// goCallRefusal is why GoCall made no call of the host function of cell, the first of the states its
// slow way is for that holds.
func (vm *VM) goCallRefusal(cell uint32, construct bool) string {
	switch {
	case vm.hostFuncs[vm.readU32(cell, value.FuncTargetOff)] == nil:
		return "nofunc"
	case construct && !vm.hostConstructable(cell):
		return "notctor"
	}
	return "realm"
}

// goHostRefusal is why goHost made no call, the stack top sp and depth host calls deep.
func (vm *VM) goHostRefusal(sp uint64, depth int) string {
	switch {
	case vm.pendingNewTarget.Kind != value.KindUndefined:
		return "newtarget"
	case depth != 0 && uintptr(sp)-vm.mem.StackBase() <= vm.hostFrameMark:
		return "frame"
	}
	return "pressure"
}

// countGoCall counts a host call GoCall made in place under key, its call's census key (none without
// the census).
func (vm *VM) countGoCall(key string) {
	if key != "" {
		vm.census[key]++
	}
}

// censusKey names instruction ip of flat function idx running in frame: its op and what it works on.
func (vm *VM) censusKey(frame mem.Ref, idx int, ip uint32) string {
	fn := vm.protoRef(uint32(idx))
	op, a, b, c := bytecode.DecodeAt(vm.modules[vm.fnRefMid(uint32(idx))].art.Code, int(fn.Entry)+int(ip)*bytecode.InstrSize)
	key := op.String()
	switch op {
	case bytecode.OpCall, bytecode.OpConstruct:
		key += " " + vm.censusCallee(vm.getReg(frame, b+1))
		if op == bytecode.OpConstruct && strings.Contains(key, "host") && c > 0 {
			key += " a=" + vm.censusArg(vm.getReg(frame, b+2))
		}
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
			for _, v := range args[:min(len(args), 2)] {
				if cell, ok := vm.regExpInternal(v); ok {
					key += " " + vm.censusRegExp(cell)
					break
				}
			}
			// What call and apply forward to: Function.prototype's this, Reflect.apply's first argument.
			if strings.Contains(key, " host call ") || strings.Contains(key, " host apply ") {
				target := args[0]
				if !target.IsFunction() && len(args) > 1 {
					target = args[1]
				}
				key += " → " + vm.censusCallee(target)
			}
		}
		if op == bytecode.OpCall && strings.HasPrefix(key, "CALL js suspendable") {
			key += vm.censusAsync(vm.getReg(frame, b+1))
		}
	case bytecode.OpSuperCall, bytecode.OpSuperCallSpread:
		// The super-constructor, and what of the running constructor keeps its template from the kernel.
		if f := vm.readFuncObj(frame, fn.NumRegs); f.IsObjectLike() {
			if p := vm.readU32(f.Ref(), value.ObjProtoOff); p != 0 {
				key += " " + vm.censusCallee(vm.refValue(p))
			}
		}
		if fn.FieldInit != 0 {
			key += " fields"
		}
		if fn.DerivedThisBoxReg != 0 {
			key += " thisbox"
		}
	case bytecode.OpGetProp:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + " ." + vm.censusName(c)
	case bytecode.OpSetProp:
		key += " " + vm.censusRecv(vm.getReg(frame, a)) + " ." + vm.censusName(b)
		if o := vm.getReg(frame, a); key == "SETPROP arr .length" && o.IsObjectLike() {
			key += vm.censusArrayLength(o.Ref(), vm.getReg(frame, c))
		}
	case bytecode.OpGetIndex, bytecode.OpDeleteIndex:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + " [" + vm.censusRecv(vm.getReg(frame, c)) + "]"
	case bytecode.OpIn:
		key += " " + vm.censusRecv(vm.getReg(frame, c)) + " [" + vm.censusRecv(vm.getReg(frame, b)) + "]"
	case bytecode.OpToString:
		key += " " + vm.censusKind(vm.getReg(frame, b))
	case bytecode.OpThrow:
		// What is thrown, and an error's name and message head: which code throws as control flow.
		v := vm.getReg(frame, a)
		key += fmt.Sprintf(" rethrow=%d %s", b, vm.censusRecv(v))
		if v.IsObjectLike() {
			for _, name := range []string{"name", "message"} {
				if k, err := vm.internPropKey(name); err == nil {
					if s, ok := vm.getProp(v.Ref(), k); ok && s.IsString() {
						text := vm.strContentBE(s.Ref())
						key += " " + strconv.Quote(text[:min(len(text), 40)])
					}
				}
			}
		}
	case bytecode.OpDefineProp, bytecode.OpDefineGetter:
		key += " " + vm.censusRecv(vm.getReg(frame, a)) + " ." + vm.censusName(b)
	case bytecode.OpPushHandler:
		if fn.IsAsync || fn.IsGenerator {
			key += " suspendable"
		}
		if c == 1 {
			key += " finally"
		}
		key += fmt.Sprintf(" sp=%d cap=%d", min(vm.handlerSP(), 2), min(vm.handlerCap(), 9))
	case bytecode.OpSetIndex:
		key += " " + vm.censusRecv(vm.getReg(frame, a)) + " [" + vm.censusRecv(vm.getReg(frame, b)) + "]"
	case bytecode.OpGetIterator:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + vm.censusIterMethod(vm.getReg(frame, b)) + vm.censusTag(vm.getReg(frame, b))
	case bytecode.OpIterNext:
		key += " " + vm.censusRecv(vm.getReg(frame, b)) + " next=" + vm.censusCallee(vm.getReg(frame, c)) + vm.censusTag(vm.getReg(frame, b))
	case bytecode.OpBuiltinFold:
		// The fold's this and arguments: a rope apart from a flat string, a full Map or Set table.
		key += fmt.Sprintf(" %d", c)
		for i := range 1 + int(bytecode.BuiltinFoldRowOf(int(c)).Argc) {
			r := b
			if i > 0 {
				r = b + 1 + uint16(i)
			}
			key += " " + vm.censusArg(vm.getReg(frame, r))
		}
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpBitAnd,
		bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr, bytecode.OpEq,
		bytecode.OpNeq, bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte:
		key += " " + vm.censusKind(vm.getReg(frame, b)) + ", " + vm.censusKind(vm.getReg(frame, c))
	}
	return key
}

// censusAsync is why the call of an async function or generator handed off: refused at its entry
// (with the function's reason, or "prologue" for the call kernel's own checks), or an end the kernel
// could not finish, with the end's value: "pinned" for a body whose handler stack Go made, "realm" for
// one that ended in another realm.
func (vm *VM) censusAsync(callee value.Value) string {
	if vm.mem.ReadUint8(mem.HdrHostCall) != mem.HostCallAsync {
		return " refused:" + vm.censusAsyncRefusal(callee)
	}
	acct := mem.Ref(vm.mem.ReadUint32(mem.HdrScratch0))
	gen := vm.readU32(uint32(vm.mem.ReadUint64(acct+jitcore.AsyncCallReact)), value.ReactGenOff)
	switch {
	case vm.readU32(gen, value.GenStateOff) == value.GenRunning:
		return " end:pinned"
	case uint8(vm.mem.ReadUint64(acct+jitcore.AsyncCallHStack)>>32) != vm.mem.ReadUint8(mem.HdrRealmID):
		return " end:realm"
	}
	end := "return"
	if load.IsParkExit(vm.mem.ReadUint64(acct + jitcore.AsyncCallCode)) {
		end = "await"
	}
	return " end:" + end + " " + vm.censusRecv(value.FromPair(vm.mem.ReadSlot(acct+jitcore.AsyncCallResult)))
}

// censusAsyncRefusal is fillNativeTabEntry's reason for not giving an async callee FnTabFlagAsync.
func (vm *VM) censusAsyncRefusal(callee value.Value) string {
	idx := vm.readU32(vm.objInternal(callee.Ref()), value.FuncTargetOff)
	fn, f := vm.protoRef(idx), vm.nativeFn(int(idx))
	switch {
	case f == nil:
		return "nocode"
	case fn.IsGenerator:
		return "generator"
	case fn.UsesArguments:
		return "arguments"
	case fn.HasRest:
		return "rest"
	case fn.EnvRole != bytecode.EnvNone:
		return "env"
	case vm.realmIDOf(vm.modules[vm.fnRefMid(idx)]) == realmNoDirect:
		return "realm"
	case f.Code.FrameSlots() < frameSlots(fn):
		return "frame"
	}
	return "prologue"
}

// censusIterMethod names what v's [Symbol.iterator] resolves to by a data-property walk, without
// running a getter.
func (vm *VM) censusIterMethod(v value.Value) string {
	if !v.IsObjectLike() || vm.symIterator == 0 {
		return ""
	}
	cell, off, flags, found := vm.lookupMember(v.Ref(), vm.symIterator)
	if !found || flags&value.PropAccessor != 0 {
		return " @@iterator=?"
	}
	return " @@iterator=" + vm.censusCallee(vm.entryValue(cell, off))
}

// censusTag is v's @@toStringTag when a data property gives one.
func (vm *VM) censusTag(v value.Value) string {
	if !v.IsObjectLike() || vm.symToStringTag == 0 {
		return ""
	}
	cell, off, flags, found := vm.lookupMember(v.Ref(), vm.symToStringTag)
	if !found || flags&value.PropAccessor != 0 {
		return " tag=?"
	}
	if t := vm.entryValue(cell, off); t.IsString() {
		return " tag=" + vm.strContentBE(t.Ref())
	}
	return " tag=?"
}

// censusName is property-name constant idx's content.
func (vm *VM) censusName(idx uint16) string {
	if ref, ok := vm.propKeyRef(idx); ok {
		return vm.strContentBE(ref)
	}
	return "?"
}

// censusRegExp is a RegExp's literal: its source (cut at 48 characters) and flags.
func (vm *VM) censusRegExp(cell uint32) string {
	src := []rune(vm.strContentBE(vm.readU32(cell, value.ReSourceOff)))
	if len(src) > 48 {
		src = append(src[:48], '…')
	}
	s := "/" + string(src) + "/"
	for i, f := range "dgimsuvy" {
		if vm.readU32(cell, value.ReFlagsOff)&(1<<i) != 0 {
			s += string(f)
		}
	}
	return s
}

// censusRecv names what a receiver or a key is: a primitive's kind (a short string's content too, a
// long one a rope or not), an object's by its internal cell.
func (vm *VM) censusRecv(v value.Value) string {
	switch {
	case v.IsString():
		// A long string is not read: a loop indexing one would read all of it at every step.
		if vm.strLen(v.Ref()) <= 24 {
			return "str " + strconv.Quote(vm.strContentBE(v.Ref()))
		}
		if vm.mem.Cell(mem.Ref(v.Ref())).Tag == value.TagConsString {
			return "rope"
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

// censusArg is censusKind telling a rope from a flat string and a full Map or Set table.
func (vm *VM) censusArg(v value.Value) string {
	if v.IsString() {
		if vm.mem.Cell(mem.Ref(v.Ref())).Tag == value.TagConsString {
			return "rope"
		}
		return "str"
	}
	s := vm.censusRecv(v)
	if v.IsObjectLike() {
		if t := vm.objInternal(v.Ref()); t != 0 {
			if tag := vm.mem.Cell(mem.Ref(t)).Tag; tag == value.TagMapTable || tag == value.TagSetTable {
				if g := vm.geometry(t); vm.readU32(t, value.HTUsedOff) == g.DataCap {
					s += " full"
				}
			}
		}
	}
	return s
}

// censusArrayLength is what an array's length store asks of it: shrink, grow or keep, and what the
// kernel refuses (a holey array, own properties, a non-writable length, an extensibility flag).
func (vm *VM) censusArrayLength(o uint32, n value.Value) string {
	e := vm.arrayElements(o)
	if e == 0 || vm.mem.Cell(mem.Ref(e)).Tag != value.TagElements {
		return " dict"
	}
	s := " kind" + strconv.Itoa(int(n.Kind))
	if n.Kind == value.KindNumber {
		switch l := float64(vm.readU32(e, value.ElemLengthOff)); {
		case n.Number() < l:
			s = " shrink"
		case n.Number() > l:
			s = " grow"
		default:
			s = " same"
		}
	}
	if vm.elemFmt(e)&value.ElemFmtHoleyBit != 0 {
		s += " holey"
	}
	if vm.readU32(o, value.ObjCountOff) != 0 {
		s += " own"
	}
	if !vm.arrayLengthWritable(e) {
		s += " ro"
	}
	if vm.readU32(o, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjWatched|value.ObjNonExtensible) != 0 {
		s += " flags"
	}
	return s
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
