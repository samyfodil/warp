package tier2

import "fmt"

// sig is an op's fixed signature: its argument and result representations. Ops whose arguments vary
// (Const, Phi, Copy, CallDirect, CallKernel, Generic) have none.
type sig struct {
	args []Rep
	res  Rep
}

var (
	i32x2 = []Rep{RepInt32, RepInt32}
	f64x2 = []Rep{RepFloat64, RepFloat64}
	tag1  = []Rep{RepTagged}
	f64x1 = []Rep{RepFloat64}
	word1 = []Rep{RepWord}
	word2 = []Rep{RepWord, RepWord}
	word3 = []Rep{RepWord, RepWord, RepWord}
)

var sigs = map[Op]sig{
	OpLoadConst: {nil, RepTagged}, OpLoadReg: {nil, RepTagged}, OpThis: {nil, RepTagged}, OpParam: {nil, RepTagged},
	OpGenericTest: {nil, RepBool},
	OpAddI32:      {i32x2, RepInt32}, OpSubI32: {i32x2, RepInt32}, OpMulI32: {i32x2, RepInt32}, OpModI32: {i32x2, RepInt32},
	OpNegI32: {[]Rep{RepInt32}, RepInt32}, OpAndI32: {i32x2, RepInt32}, OpOrI32: {i32x2, RepInt32},
	OpXorI32: {i32x2, RepInt32}, OpShlI32: {i32x2, RepInt32}, OpSarI32: {i32x2, RepInt32},
	OpNotI32: {[]Rep{RepInt32}, RepInt32},
	OpAddF64: {f64x2, RepFloat64}, OpSubF64: {f64x2, RepFloat64}, OpMulF64: {f64x2, RepFloat64},
	OpDivF64: {f64x2, RepFloat64}, OpModF64: {f64x2, RepFloat64}, OpNegF64: {[]Rep{RepFloat64}, RepFloat64},
	OpShrUF64:  {i32x2, RepFloat64},
	OpI32ToF64: {[]Rep{RepInt32}, RepFloat64}, OpF64ToI32: {[]Rep{RepFloat64}, RepInt32},
	OpCheckI32: {tag1, RepInt32}, OpCheckF64: {tag1, RepFloat64}, OpF64CheckI32: {[]Rep{RepFloat64}, RepInt32},
	OpBoxI32: {[]Rep{RepInt32}, RepTagged}, OpBoxF64: {[]Rep{RepFloat64}, RepTagged},
	OpBoxBool: {[]Rep{RepBool}, RepTagged}, OpCheckBool: {tag1, RepBool}, OpTruthy: {tag1, RepBool},
	OpLtI32: {i32x2, RepBool}, OpLeI32: {i32x2, RepBool}, OpGtI32: {i32x2, RepBool}, OpGeI32: {i32x2, RepBool},
	OpEqI32: {i32x2, RepBool}, OpNeI32: {i32x2, RepBool},
	OpLtF64: {f64x2, RepBool}, OpLeF64: {f64x2, RepBool}, OpGtF64: {f64x2, RepBool}, OpGeF64: {f64x2, RepBool},
	OpEqF64: {f64x2, RepBool}, OpNeF64: {f64x2, RepBool},
	OpNot: {[]Rep{RepBool}, RepBool}, OpStrictEq: {[]Rep{RepTagged, RepTagged}, RepBool},
	OpIsNullish: {tag1, RepBool}, OpKindIs: {tag1, RepBool},
	OpCheckToken: {tag1, RepTagged}, OpCheckPlain: {tag1, RepTagged}, OpLoadField: {tag1, RepTagged}, OpLoadProto: {tag1, RepTagged}, OpCheckShape: {tag1, RepNone},
	OpStoreField: {[]Rep{RepTagged, RepTagged}, RepNone}, OpCheckEpoch: {nil, RepNone},
	OpLoadSlot: {tag1, RepTagged}, OpStoreSlot: {[]Rep{RepTagged, RepTagged}, RepNone},
	OpLoadHolder: {nil, RepTagged}, OpCheckCallee: {tag1, RepTagged}, OpNewObject: {nil, RepTagged},
	OpNewInstance: {tag1, RepTagged}, OpAppendProp: {[]Rep{RepTagged, RepTagged}, RepNone},
	OpIsCallee: {tag1, RepBool}, OpProvenCallee: {tag1, RepTagged}, OpCheckBound: {tag1, RepTagged},
	OpBoundThis: {tag1, RepTagged}, OpBoundArg: {tag1, RepTagged}, OpLoadAccessor: {tag1, RepTagged},
	OpLoadGlobal: {nil, RepTagged}, OpCheckIntrinsic: {tag1, RepNone},
	OpLoadLength: {tag1, RepInt32}, OpLoadElem: {[]Rep{RepTagged, RepInt32}, RepTagged},
	OpStoreElem: {[]Rep{RepTagged, RepInt32, RepTagged}, RepNone},
	OpAbsF64:    {f64x1, RepFloat64}, OpFloorF64: {f64x1, RepFloat64}, OpCeilF64: {f64x1, RepFloat64},
	OpTruncF64: {f64x1, RepFloat64}, OpRoundF64: {f64x1, RepFloat64}, OpSqrtF64: {f64x1, RepFloat64},
	OpPowHalfF64: {f64x1, RepFloat64}, OpMinF64: {f64x2, RepFloat64}, OpMaxF64: {f64x2, RepFloat64},
	OpImulI32: {i32x2, RepInt32},
	OpReload:  {[]Rep{RepNone}, RepTagged},
	OpPoll:    {nil, RepNone}, OpFuncObj: {nil, RepTagged}, OpUpvalBox: {tag1, RepTagged}, OpLoadBox: {tag1, RepTagged},
	OpStoreBox: {[]Rep{RepTagged, RepTagged}, RepNone}, OpCheckInit: {tag1, RepTagged},
	OpKArgc: {nil, RepWord}, OpKArgKind: {nil, RepWord}, OpKArgPayload: {nil, RepWord},
	OpKLoad8: {word1, RepWord}, OpKLoad16: {word1, RepWord}, OpKLoad32: {word1, RepWord}, OpKLoad64: {word1, RepWord},
	OpKStore8: {word2, RepNone}, OpKStore32: {word2, RepNone}, OpKStore64: {word2, RepNone},
	OpKAdd: {word2, RepWord}, OpKSub: {word2, RepWord}, OpKMul: {word2, RepWord}, OpKMul32: {word2, RepWord}, OpKAnd: {word2, RepWord},
	OpKOr: {word2, RepWord}, OpKXor: {word2, RepWord}, OpKShl: {word1, RepWord}, OpKShrU: {word1, RepWord},
	OpKSar: {word1, RepWord}, OpKNot: {word1, RepWord}, OpKZext32: {word1, RepWord}, OpKI2F: {word1, RepWord}, OpKF2I: {word1, RepWord},
	OpKEq: {word2, RepBool}, OpKNe: {word2, RepBool}, OpKLtU: {word2, RepBool}, OpKLeU: {word2, RepBool},
	OpKGtU: {word2, RepBool}, OpKGeU: {word2, RepBool}, OpKLt: {word2, RepBool}, OpKLe: {word2, RepBool},
	OpKGt: {word2, RepBool}, OpKGe: {word2, RepBool}, OpKPair: {word2, RepTagged}, OpKArgAt: {word1, RepWord},
	OpKDivU: {word2, RepWord}, OpKRemU: {word2, RepWord},
	OpKFAdd: {word2, RepWord}, OpKFSub: {word2, RepWord}, OpKFMul: {word2, RepWord}, OpKFDiv: {word2, RepWord}, OpKFSqrt: {word1, RepWord}, OpKFMA: {word3, RepWord},
	OpKFEq: {word2, RepBool}, OpKFNe: {word2, RepBool}, OpKFLt: {word2, RepBool}, OpKFNlt: {word2, RepBool},
	OpKFLe: {word2, RepBool}, OpKFNle: {word2, RepBool},
}

// Check verifies f's structure: edges agree, phis have one argument per predecessor, arguments
// live in f, representations match each op's signature, guards and safe points carry a state, and
// every block ends as its kind says. It reports the first violation.
func Check(f *Func) error {
	in := make(map[*Block]bool, len(f.Blocks))
	for _, b := range f.Blocks {
		in[b] = true
	}
	defined := make(definedSet, f.NumValues())
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			defined[v.ID] = v
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Succs {
			if !in[s] || !hasBlock(s.Preds, b) {
				return fmt.Errorf("b%d -> b%d: edge missing on the successor", b.ID, s.ID)
			}
		}
		for _, p := range b.Preds {
			if !in[p] || !hasBlock(p.Succs, b) {
				return fmt.Errorf("b%d <- b%d: edge missing on the predecessor", b.ID, p.ID)
			}
		}
		want := map[BlockKind]int{BlockPlain: 1, BlockIf: 2, BlockReturn: 0, BlockDeopt: 0, BlockThrow: 0, BlockDecline: 0}[b.Kind]
		if len(b.Succs) != want {
			return fmt.Errorf("b%d (%s) has %d successors", b.ID, b.Kind, len(b.Succs))
		}
		switch b.Kind {
		case BlockIf:
			if b.Control == nil || b.Control.Rep != RepBool {
				return fmt.Errorf("b%d: if needs a bool control", b.ID)
			}
		case BlockReturn:
			if f.Kernel != "" {
				if b.Control == nil || b.Control.Op != OpKPair {
					return fmt.Errorf("b%d: a kernel's return needs a pair control", b.ID)
				}
			} else if b.Control == nil || b.Control.Rep != RepTagged || b.State == nil {
				return fmt.Errorf("b%d: return needs a tagged control and a state", b.ID)
			}
		case BlockDeopt:
			if b.State == nil {
				return fmt.Errorf("b%d: deopt needs a state", b.ID)
			}
		}
		if b.Control != nil && !defined.has(b.Control) {
			return fmt.Errorf("b%d: control v%d is not in the function", b.ID, b.Control.ID)
		}
		if err := checkState(b.Entry, defined); err != nil {
			return fmt.Errorf("b%d entry: %v", b.ID, err)
		}
		if err := checkState(b.State, defined); err != nil {
			return fmt.Errorf("b%d: %v", b.ID, err)
		}
		phis := true
		for _, v := range b.Values {
			if v.Block != b {
				return fmt.Errorf("v%d: in b%d but says b%d", v.ID, b.ID, v.Block.ID)
			}
			if v.Op == OpPhi {
				if !phis {
					return fmt.Errorf("v%d: phi after a non-phi", v.ID)
				}
				if len(v.Args) != len(b.Preds) {
					return fmt.Errorf("v%d: phi has %d args for %d preds", v.ID, len(v.Args), len(b.Preds))
				}
				for _, a := range v.Args {
					if a.Rep != v.Rep {
						return fmt.Errorf("v%d: phi <%s> has a <%s> arg v%d", v.ID, v.Rep, a.Rep, a.ID)
					}
				}
			} else {
				phis = false
			}
			for _, a := range v.Args {
				if !defined.has(a) {
					return fmt.Errorf("v%d: arg v%d is not in the function", v.ID, a.ID)
				}
			}
			if s, ok := sigs[v.Op]; ok {
				if v.Rep != s.res {
					return fmt.Errorf("v%d: %s is <%s>, want <%s>", v.ID, v.Op, v.Rep, s.res)
				}
				if len(v.Args) != len(s.args) {
					return fmt.Errorf("v%d: %s has %d args, want %d", v.ID, v.Op, len(v.Args), len(s.args))
				}
				for i, a := range v.Args {
					if a.Rep != s.args[i] {
						return fmt.Errorf("v%d: %s arg %d is <%s>, want <%s>", v.ID, v.Op, i, a.Rep, s.args[i])
					}
				}
			}
			if (v.Op.IsGuard() || v.Op.IsSafePoint()) && v.State == nil {
				return fmt.Errorf("v%d: %s needs a state", v.ID, v.Op)
			}
			if err := checkState(v.State, defined); err != nil {
				return fmt.Errorf("v%d: %v", v.ID, err)
			}
		}
	}
	return nil
}

func checkState(s *FrameState, defined definedSet) error {
	for ; s != nil; s = s.Outer {
		for r, v := range s.Regs {
			if v != nil && !defined.has(v) {
				return fmt.Errorf("state %s: r%d is v%d, not in the function", s.Fn.Proto.Name, r, v.ID)
			}
		}
		for _, v := range []*Value{s.This, s.Callee} {
			if v != nil && !defined.has(v) {
				return fmt.Errorf("state %s: v%d not in the function", s.Fn.Proto.Name, v.ID)
			}
		}
	}
	return nil
}

// definedSet is the values in a function, by ID.
type definedSet []*Value

func (d definedSet) has(v *Value) bool { return v.ID >= 0 && int(v.ID) < len(d) && d[v.ID] == v }

func hasBlock(bs []*Block, b *Block) bool {
	for _, x := range bs {
		if x == b {
			return true
		}
	}
	return false
}
