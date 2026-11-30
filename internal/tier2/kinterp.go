package tier2

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/samyfodil/warp/internal/value"
)

// KernelMem is what a builtin kernel's Func runs on in RunKernel: the arena's bytes, the call's
// operand region (the receiver, the function, then the arguments) and its argument count.
type KernelMem struct {
	Arena  []byte
	Region []value.Value
	Argc   int
	// Steps bounds the run (0: 1<<20 values), so that a kernel that loops forever fails a test
	// rather than hanging it.
	Steps int
}

// RunKernel runs kernel Func f (Func.Kernel) on m as its machine code would: its answer, or declined
// when it hands the call to the Go builtin. An error is a fault the machine code would have made (a
// read past the arena or the region) or a malformed Func.
func RunKernel(f *Func, m *KernelMem) (ans value.Value, declined bool, err error) {
	if f.Kernel == "" {
		return value.Value{}, false, errors.New("tier2: not a kernel")
	}
	vals := make([]uint64, f.NumValues())
	steps := m.Steps
	if steps == 0 {
		steps = 1 << 20
	}
	b, prev := f.Entry(), (*Block)(nil)
	for {
		if prev != nil {
			pi := predIndex(b, prev)
			var phis []uint64
			for _, v := range b.Values {
				if v.Op != OpPhi {
					break
				}
				phis = append(phis, vals[v.Args[pi].ID])
			}
			for i, x := range phis {
				vals[b.Values[i].ID] = x
			}
		}
		for _, v := range b.Values {
			if v.Op == OpPhi {
				continue
			}
			if steps--; steps < 0 {
				return value.Value{}, false, fmt.Errorf("kernel %s: step limit", f.Kernel)
			}
			x, err := kernelEval(v, vals, m)
			if err != nil {
				return value.Value{}, false, fmt.Errorf("kernel %s v%d: %v", f.Kernel, v.ID, err)
			}
			vals[v.ID] = x
		}
		switch b.Kind {
		case BlockPlain:
			prev, b = b, b.Succs[0]
		case BlockIf:
			next := b.Succs[1]
			if vals[b.Control.ID] != 0 {
				next = b.Succs[0]
			}
			prev, b = b, next
		case BlockReturn:
			p := b.Control
			return value.Value{Kind: vals[p.Args[0].ID], Payload: vals[p.Args[1].ID]}, false, nil
		case BlockDecline:
			return value.Value{}, true, nil
		default:
			return value.Value{}, false, fmt.Errorf("kernel %s: b%d ends as %s", f.Kernel, b.ID, b.Kind)
		}
	}
}

func kernelEval(v *Value, vals []uint64, m *KernelMem) (uint64, error) {
	arg := func(i int) uint64 { return vals[v.Args[i].ID] }
	at := func(n uint64) (int, error) {
		a := arg(0) + uint64(v.Aux)
		if a+n > uint64(len(m.Arena)) || a+n < a {
			return 0, fmt.Errorf("%s at %#x past the arena (%#x)", v.Op, a, len(m.Arena))
		}
		return int(a), nil
	}
	b2u := func(c bool) uint64 {
		if c {
			return 1
		}
		return 0
	}
	switch v.Op {
	case OpConst:
		return uint64(v.Aux), nil
	case OpCopy:
		return arg(0), nil
	case OpKArgc:
		return uint64(m.Argc), nil
	case OpKArgKind, OpKArgPayload:
		if v.Aux < 0 || int(v.Aux) >= len(m.Region) {
			return 0, fmt.Errorf("operand pair %d past the region (%d)", v.Aux, len(m.Region))
		}
		if v.Op == OpKArgKind {
			return uint64(m.Region[v.Aux].Kind), nil
		}
		return m.Region[v.Aux].Payload, nil
	case OpKArgAt:
		i := arg(0) + 2
		if i >= uint64(len(m.Region)) {
			return 0, fmt.Errorf("argument %d past the region (%d)", arg(0), len(m.Region))
		}
		if v.Aux == 0 {
			return uint64(m.Region[i].Kind), nil
		}
		return m.Region[i].Payload, nil
	case OpKLoad8, OpKLoad16, OpKLoad32, OpKLoad64:
		n := map[Op]uint64{OpKLoad8: 1, OpKLoad16: 2, OpKLoad32: 4, OpKLoad64: 8}[v.Op]
		a, err := at(n)
		if err != nil {
			return 0, err
		}
		switch n {
		case 1:
			return uint64(m.Arena[a]), nil
		case 2:
			return uint64(binary.LittleEndian.Uint16(m.Arena[a:])), nil
		case 4:
			return uint64(binary.LittleEndian.Uint32(m.Arena[a:])), nil
		}
		return binary.LittleEndian.Uint64(m.Arena[a:]), nil
	case OpKStore8, OpKStore32, OpKStore64:
		n := map[Op]uint64{OpKStore8: 1, OpKStore32: 4, OpKStore64: 8}[v.Op]
		a, err := at(n)
		if err != nil {
			return 0, err
		}
		switch n {
		case 1:
			m.Arena[a] = byte(arg(1))
		case 4:
			binary.LittleEndian.PutUint32(m.Arena[a:], uint32(arg(1)))
		default:
			binary.LittleEndian.PutUint64(m.Arena[a:], arg(1))
		}
		return 0, nil
	case OpKAdd:
		return arg(0) + arg(1), nil
	case OpKSub:
		return arg(0) - arg(1), nil
	case OpKMul:
		return arg(0) * arg(1), nil
	case OpKMul32:
		return uint64(uint32(arg(0)) * uint32(arg(1))), nil
	case OpKDivU, OpKRemU:
		if arg(1) == 0 {
			return 0, fmt.Errorf("%v by 0", v.Op)
		}
		if v.Op == OpKDivU {
			return arg(0) / arg(1), nil
		}
		return arg(0) % arg(1), nil
	case OpKAnd:
		return arg(0) & arg(1), nil
	case OpKOr:
		return arg(0) | arg(1), nil
	case OpKXor:
		return arg(0) ^ arg(1), nil
	case OpKShl:
		return arg(0) << (v.Aux & 63), nil
	case OpKShrU:
		return arg(0) >> (v.Aux & 63), nil
	case OpKSar:
		return uint64(int64(arg(0)) >> (v.Aux & 63)), nil
	case OpKNot:
		return ^arg(0), nil
	case OpKZext32:
		return uint64(uint32(arg(0))), nil
	case OpKI2F:
		return KI2F(arg(0)), nil
	case OpKF2I:
		return KF2I(arg(0)), nil
	case OpKEq:
		return b2u(arg(0) == arg(1)), nil
	case OpKNe:
		return b2u(arg(0) != arg(1)), nil
	case OpKLtU:
		return b2u(arg(0) < arg(1)), nil
	case OpKLeU:
		return b2u(arg(0) <= arg(1)), nil
	case OpKGtU:
		return b2u(arg(0) > arg(1)), nil
	case OpKGeU:
		return b2u(arg(0) >= arg(1)), nil
	case OpKLt:
		return b2u(int64(arg(0)) < int64(arg(1))), nil
	case OpKLe:
		return b2u(int64(arg(0)) <= int64(arg(1))), nil
	case OpKGt:
		return b2u(int64(arg(0)) > int64(arg(1))), nil
	case OpKGe:
		return b2u(int64(arg(0)) >= int64(arg(1))), nil
	case OpKPair:
		return 0, nil
	case OpKFSqrt:
		return KFloat(v.Op, arg(0), 0), nil
	case OpKFMA:
		return KFMA(arg(0), arg(1), arg(2)), nil
	case OpKFAdd, OpKFSub, OpKFMul, OpKFDiv, OpKFEq, OpKFNe, OpKFLt, OpKFNlt, OpKFLe, OpKFNle:
		return KFloat(v.Op, arg(0), arg(1)), nil
	}
	return 0, fmt.Errorf("%s is not a kernel op", v.Op)
}

// KI2F is OpKI2F of x.
func KI2F(x uint64) uint64 { return math.Float64bits(float64(int64(x))) }

// KF2I is OpKF2I of x: past the range it is defined in, the word amd64's conversion makes.
func KF2I(x uint64) uint64 {
	f := math.Float64frombits(x)
	if !(f >= -1<<63 && f < 1<<63) {
		return 1 << 63
	}
	return uint64(int64(f))
}

// KFMA is OpKFMA of the float64 bits x, y and z.
func KFMA(x, y, z uint64) uint64 {
	return math.Float64bits(math.FMA(math.Float64frombits(x), math.Float64frombits(y), math.Float64frombits(z)))
}

// KFloat is float op op of the float64 bits x and y (y unused by OpKFSqrt); a compare is 0 or 1.
func KFloat(op Op, x, y uint64) uint64 {
	a, b := math.Float64frombits(x), math.Float64frombits(y)
	switch op {
	case OpKFAdd:
		return math.Float64bits(a + b)
	case OpKFSub:
		return math.Float64bits(a - b)
	case OpKFMul:
		return math.Float64bits(a * b)
	case OpKFDiv:
		return math.Float64bits(a / b)
	case OpKFSqrt:
		return math.Float64bits(math.Sqrt(a))
	case OpKFEq:
		return f2u(a == b)
	case OpKFNe:
		return f2u(!(a == b))
	case OpKFLt:
		return f2u(a < b)
	case OpKFNlt:
		return f2u(!(a < b))
	case OpKFLe:
		return f2u(a <= b)
	case OpKFNle:
		return f2u(!(a <= b))
	}
	panic("tier2: not a float op")
}

func f2u(c bool) uint64 {
	if c {
		return 1
	}
	return 0
}
