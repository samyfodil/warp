package tier2

import (
	"fmt"
	"strings"
)

// String prints f, one line per value, for tests and debugging.
func (f *Func) String() string {
	var sb strings.Builder
	name := f.Kernel
	if f.Fn != nil {
		name = f.Fn.Proto.Name
	}
	fmt.Fprintf(&sb, "func %s\n", name)
	for _, b := range f.Blocks {
		fmt.Fprintf(&sb, "b%d (pc %d) %s", b.ID, b.PC, b.Kind)
		if len(b.Preds) > 0 {
			sb.WriteString(" <-")
			for _, p := range b.Preds {
				fmt.Fprintf(&sb, " b%d", p.ID)
			}
		}
		sb.WriteByte('\n')
		for _, v := range b.Values {
			fmt.Fprintf(&sb, "  %s\n", v.LongString())
		}
		switch b.Kind {
		case BlockPlain:
			if len(b.Succs) > 0 {
				fmt.Fprintf(&sb, "  -> b%d\n", b.Succs[0].ID)
			}
		case BlockIf:
			fmt.Fprintf(&sb, "  if v%d -> b%d b%d\n", b.Control.ID, b.Succs[0].ID, b.Succs[1].ID)
		case BlockReturn:
			fmt.Fprintf(&sb, "  return v%d\n", b.Control.ID)
		case BlockDeopt:
			fmt.Fprintf(&sb, "  deopt %s\n", b.State)
		case BlockThrow:
			sb.WriteString("  throw\n")
		case BlockDecline:
			sb.WriteString("  decline\n")
		}
	}
	return sb.String()
}

// LongString is v as "vN = Op <rep> args [aux] [state]".
func (v *Value) LongString() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "v%d = %s <%s>", v.ID, v.Op, v.Rep)
	for _, a := range v.Args {
		fmt.Fprintf(&sb, " v%d", a.ID)
	}
	switch v.Op {
	case OpConst:
		switch v.Rep {
		case RepTagged:
			fmt.Fprintf(&sb, " {%d %#x}", v.AuxV.Kind, v.AuxV.Payload)
		case RepFloat64:
			fmt.Fprintf(&sb, " %v", v.Float())
		default:
			fmt.Fprintf(&sb, " %d", v.Aux)
		}
	case OpLoadConst, OpLoadReg, OpParam, OpGeneric, OpGenericTest, OpKindIs, OpCheckToken, OpLoadField, OpStoreField, OpLoadProto, OpCheckShape, OpLoadSlot, OpStoreSlot,
		OpCheckEpoch, OpLoadHolder, OpCallKernel, OpUpvalBox, OpCheckCallee, OpKArgKind, OpKArgPayload, OpKLoad8,
		OpKLoad16, OpKLoad32, OpKLoad64, OpKStore8, OpKStore32, OpKStore64, OpKShl, OpKShrU, OpKSar, OpKArgAt,
		OpNewObject, OpNewInstance, OpAppendProp, OpReload:
		fmt.Fprintf(&sb, " [%d]", v.Aux)
		if (v.Op == OpGeneric || v.Op == OpGenericTest) && v.State != nil {
			op, _, _, _ := v.State.Fn.Instr(int(v.Aux))
			fmt.Fprintf(&sb, " %s", op)
		}
	}
	if v.State != nil {
		fmt.Fprintf(&sb, " %s", v.State)
	}
	return sb.String()
}

func (s *FrameState) String() string {
	var sb strings.Builder
	for ; s != nil; s = s.Outer {
		fmt.Fprintf(&sb, "@%s:%d{", s.Fn.Proto.Name, s.PC)
		first := true
		for r, v := range s.Regs {
			if v == nil {
				continue
			}
			if !first {
				sb.WriteByte(' ')
			}
			first = false
			fmt.Fprintf(&sb, "r%d=v%d", r, v.ID)
		}
		sb.WriteByte('}')
	}
	return sb.String()
}
